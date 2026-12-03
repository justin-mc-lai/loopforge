package httpapi

import (
	"net/http"

	"agentflow/internal/preset"

	"github.com/gin-gonic/gin"
)

// presetHandlers serves the read-only preset combo catalog. Preflight and
// risk-gate endpoints share the same handler in later PRs.
type presetHandlers struct {
	*deps
}

func registerPresetRoutes(g *gin.Engine, h *presetHandlers) {
	g.GET("/api/preset-combos", h.list)
	g.GET("/api/preset-combos/:id", h.get)
	g.POST("/api/preset-combos/preflight", h.preflight)
}

func (h *presetHandlers) list(c *gin.Context) {
	if err := preset.ValidateRegistry(); err != nil {
		c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": preset.All()})
}

func (h *presetHandlers) get(c *gin.Context) {
	combo, ok := preset.Get(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, map[string]string{"error": "preset combo not found"})
		return
	}
	c.JSON(http.StatusOK, combo)
}

func (h *presetHandlers) preflight(c *gin.Context) {
	var input preset.PreflightInput
	if !decode(c, &input) {
		return
	}
	report, err := preset.EvaluatePreflight(input)
	if err != nil {
		c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, report)
}
