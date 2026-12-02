package httpapi

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

// capabilityPackagesHandlers owns the capability package contract: import,
// read, integrity report and export. Materialization and provider adapters
// consume this API; nothing here installs or executes a package.
type capabilityPackagesHandlers struct {
	*deps
}

// capabilityPackageImportBodyLimit leaves room for base64 expansion of a
// 64 MiB package plus manifest metadata.
const capabilityPackageImportBodyLimit int64 = 160 << 20

func registerCapabilityPackageRoutes(g *gin.Engine, h *capabilityPackagesHandlers) {
	g.GET("/api/capability-packages", h.list)
	g.POST("/api/capability-packages/import", h.importPackage)
	g.GET("/api/capability-packages/:id", h.detail)
	g.GET("/api/capability-packages/:id/versions/:version", h.version)
	g.GET("/api/capability-packages/:id/versions/:version/integrity", h.integrity)
	g.GET("/api/capability-packages/:id/versions/:version/export", h.export)
	g.POST("/api/capability-packages/:id/disable", h.disable)
	g.POST("/api/capability-packages/:id/enable", h.enable)
}

// capabilityPackageSummary keeps the list response useful without shipping
// every manifest: the latest version, its hash and the entry status counts.
type capabilityPackageSummary struct {
	domain.CapabilityPackage
	ManifestHash string         `json:"manifestHash,omitempty"`
	EntryCounts  map[string]int `json:"entryCounts,omitempty"`
}

type capabilityPackageDetail struct {
	Package     domain.CapabilityPackage          `json:"package"`
	Version     *domain.CapabilityPackageVersion  `json:"version,omitempty"`
	Integrity   *domain.CapabilityIntegrityReport `json:"integrity,omitempty"`
	EntryCounts map[string]int                    `json:"entryCounts,omitempty"`
}

// canWriteCapabilityPackage mirrors catalog asset writes: a platform-wide
// package needs an administrator; a project package needs project write
// access.
func (h *capabilityPackagesHandlers) canWriteCapabilityPackage(c *gin.Context, projectID string) bool {
	if strings.TrimSpace(projectID) == "" {
		return h.requirePlatformAdmin(c)
	}
	return h.requireProjectWriter(c, projectID)
}

func (h *capabilityPackagesHandlers) canReadCapabilityPackage(c *gin.Context, projectID string) bool {
	if strings.TrimSpace(projectID) == "" {
		return true
	}
	return h.requireProjectReader(c, projectID)
}

// capabilityReadError answers a server-side read failure with 500 and a
// generic message; the database detail goes to the server log. A missing
// version keeps its 404, and client faults never reach this helper.
func capabilityReadError(c *gin.Context, action string, err error) {
	if errors.Is(err, repo.ErrCapabilityPackageVersionNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "capability package version not found"})
		return
	}
	log.Printf("capability package %s: %v", action, err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "capability package read failed"})
}

func (h *capabilityPackagesHandlers) list(c *gin.Context) {
	pkgs, err := h.repo.CapabilityPackages()
	if err != nil {
		capabilityReadError(c, "list", err)
		return
	}
	projectID := strings.TrimSpace(c.Query("projectId"))
	allowed, restricted := h.visibleProjectIDSet(c.Request)
	out := make([]capabilityPackageSummary, 0, len(pkgs))
	for _, pkg := range pkgs {
		if projectID != "" && pkg.ProjectID != projectID && pkg.ProjectID != "" {
			continue
		}
		if restricted && pkg.ProjectID != "" && !allowed[pkg.ProjectID] {
			continue
		}
		summary := capabilityPackageSummary{CapabilityPackage: pkg}
		if version, ok := h.repo.LatestCapabilityPackageVersion(pkg.ID); ok {
			summary.ManifestHash = version.ManifestHash
			summary.EntryCounts = domain.CapabilityPackageEntryCounts(version.Entries)
		}
		out = append(out, summary)
	}
	c.JSON(http.StatusOK, out)
}

func (h *capabilityPackagesHandlers) importPackage(c *gin.Context) {
	var in domain.CapabilityPackageImport
	if !decodeLimit(c, &in, capabilityPackageImportBodyLimit) {
		return
	}
	in.Package.ID = strings.TrimSpace(in.Package.ID)
	in.Package.ProjectID = strings.TrimSpace(in.Package.ProjectID)
	// An existing package keeps its stored owner. Authorizing the body's
	// projectId would let a writer of any project re-own a platform-shared or
	// foreign package by importing a new version into it.
	existing, exists := h.repo.CapabilityPackage(in.Package.ID)
	if exists {
		if existing.ProjectID != in.Package.ProjectID {
			c.JSON(http.StatusForbidden, gin.H{"error": "能力包归属不能通过导入改变，只有当前所有者可以写入新版本"})
			return
		}
		if !h.canWriteCapabilityPackage(c, existing.ProjectID) {
			return
		}
	} else {
		if !h.canWriteCapabilityPackage(c, in.Package.ProjectID) {
			return
		}
		if in.Package.ProjectID != "" {
			if _, ok := h.repo.Project(in.Package.ProjectID); !ok {
				c.JSON(http.StatusNotFound, gin.H{"error": "project not found"})
				return
			}
		}
	}
	if user, ok := h.requestUser(c.Request, true); ok {
		in.CreatedBy = user.ID
	}
	version, files, err := domain.BuildCapabilityPackageVersion(in, time.Now().UTC())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	in.Package.LatestVersion = version.Version
	if err := h.repo.ImportCapabilityPackage(in.Package, version, files); err != nil {
		switch {
		case errors.Is(err, repo.ErrCapabilityPackageVersionExists):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		case errors.Is(err, repo.ErrCapabilityPackageOwnerMismatch):
			// The transaction re-checks the stored owner, so a concurrent
			// first import cannot slip a different owner past the pre-check.
			c.JSON(http.StatusForbidden, gin.H{"error": "能力包归属不能通过导入改变，只有当前所有者可以写入新版本"})
		default:
			respond(c, err)
		}
		return
	}
	pkg, ok := h.repo.CapabilityPackage(version.PackageID)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "capability package disappeared after import"})
		return
	}
	stored, ok := h.repo.CapabilityPackageVersion(version.PackageID, version.Version)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "capability package version disappeared after import"})
		return
	}
	report, err := h.repo.CapabilityPackageIntegrity(version.PackageID, version.Version)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "capability package integrity report unavailable"})
		return
	}
	c.JSON(http.StatusCreated, capabilityPackageDetail{
		Package: pkg, Version: &stored, Integrity: &report,
		EntryCounts: domain.CapabilityPackageEntryCounts(stored.Entries),
	})
}

// locate reads :id and the optional ?version= for the detail endpoint.
func (h *capabilityPackagesHandlers) locate(c *gin.Context) (domain.CapabilityPackage, domain.CapabilityPackageVersion, bool) {
	id := strings.TrimSpace(c.Param("id"))
	pkg, ok := h.repo.CapabilityPackage(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "capability package not found"})
		return domain.CapabilityPackage{}, domain.CapabilityPackageVersion{}, false
	}
	if !h.canReadCapabilityPackage(c, pkg.ProjectID) {
		return domain.CapabilityPackage{}, domain.CapabilityPackageVersion{}, false
	}
	var version domain.CapabilityPackageVersion
	raw := strings.TrimSpace(c.Param("version"))
	if raw == "" {
		raw = strings.TrimSpace(c.Query("version"))
	}
	if raw != "" {
		number, err := strconv.Atoi(raw)
		if err != nil || number < 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "version must be a positive integer"})
			return domain.CapabilityPackage{}, domain.CapabilityPackageVersion{}, false
		}
		version, ok = h.repo.CapabilityPackageVersion(pkg.ID, number)
	} else {
		version, ok = h.repo.LatestCapabilityPackageVersion(pkg.ID)
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "capability package version not found"})
		return domain.CapabilityPackage{}, domain.CapabilityPackageVersion{}, false
	}
	return pkg, version, true
}

func (h *capabilityPackagesHandlers) detail(c *gin.Context) {
	pkg, version, ok := h.locate(c)
	if !ok {
		return
	}
	report, err := h.repo.CapabilityPackageIntegrity(pkg.ID, version.Version)
	if err != nil {
		capabilityReadError(c, "detail", err)
		return
	}
	c.JSON(http.StatusOK, capabilityPackageDetail{
		Package: pkg, Version: &version, Integrity: &report,
		EntryCounts: domain.CapabilityPackageEntryCounts(version.Entries),
	})
}

func (h *capabilityPackagesHandlers) version(c *gin.Context) {
	pkg, version, ok := h.locate(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, capabilityPackageDetail{
		Package: pkg, Version: &version,
		EntryCounts: domain.CapabilityPackageEntryCounts(version.Entries),
	})
}

func (h *capabilityPackagesHandlers) integrity(c *gin.Context) {
	pkg, version, ok := h.locate(c)
	if !ok {
		return
	}
	report, err := h.repo.CapabilityPackageIntegrity(pkg.ID, version.Version)
	if err != nil {
		capabilityReadError(c, "integrity", err)
		return
	}
	c.JSON(http.StatusOK, report)
}

func (h *capabilityPackagesHandlers) export(c *gin.Context) {
	pkg, version, ok := h.locate(c)
	if !ok {
		return
	}
	files, err := h.repo.CapabilityPackageFiles(pkg.ID, version.Version)
	if err != nil {
		capabilityReadError(c, "export", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"packageId":    version.PackageID,
		"version":      version.Version,
		"manifestHash": version.ManifestHash,
		"entries":      version.Entries,
		"files":        domain.ExportCapabilityPackage(version, files),
	})
}

func (h *capabilityPackagesHandlers) disable(c *gin.Context) {
	h.setDisabled(c, true)
}

func (h *capabilityPackagesHandlers) enable(c *gin.Context) {
	h.setDisabled(c, false)
}

func (h *capabilityPackagesHandlers) setDisabled(c *gin.Context, disabled bool) {
	id := strings.TrimSpace(c.Param("id"))
	pkg, ok := h.repo.CapabilityPackage(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "capability package not found"})
		return
	}
	if !h.canWriteCapabilityPackage(c, pkg.ProjectID) {
		return
	}
	if err := h.repo.SetCapabilityPackageDisabled(pkg.ID, disabled); err != nil {
		respond(c, err)
		return
	}
	stored, _ := h.repo.CapabilityPackage(pkg.ID)
	c.JSON(http.StatusOK, stored)
}
