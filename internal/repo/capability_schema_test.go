package repo

import (
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"agentflow/internal/domain"
)

// gormFieldSize reads the size:N part of a gorm column tag. A string field
// without one would be stored as a database default (255/64), so the schema
// tests below require the explicit declaration.
func gormFieldSize(t *testing.T, model any, field string) int {
	t.Helper()
	f, ok := reflect.TypeOf(model).FieldByName(field)
	if !ok {
		t.Fatalf("%T has no field %s", model, field)
	}
	for _, part := range strings.Split(f.Tag.Get("gorm"), ";") {
		raw, found := strings.CutPrefix(strings.TrimSpace(part), "size:")
		if !found {
			continue
		}
		size, err := strconv.Atoi(raw)
		if err != nil || size <= 0 {
			t.Fatalf("%T.%s has invalid gorm size %q", model, field, raw)
		}
		return size
	}
	t.Fatalf("%T.%s has no explicit gorm size", model, field)
	return 0
}

// The MySQL column is authoritative: migrations/043 declared asset_kind as
// VARCHAR(16), which truncates the 18-character capability package pin kind.
// AutoMigrate never alters an existing column, so the widening must exist in
// the manual migration and match the gorm tag.
func TestRunAssetPinSchemaHoldsEveryStoredKind(t *testing.T) {
	width := gormFieldSize(t, runAssetPinRow{}, "AssetKind")
	kinds := []string{
		domain.EvoAssetAgent,
		domain.EvoAssetRule,
		domain.RunAssetKindCapabilityPackage,
	}
	longest := 0
	for _, kind := range kinds {
		if len(kind) > width {
			t.Fatalf("run_asset_pins.asset_kind size:%d cannot hold %q (%d bytes)", width, kind, len(kind))
		}
		if len(kind) > longest {
			longest = len(kind)
		}
	}
	if longest < len(domain.RunAssetKindCapabilityPackage) {
		t.Fatalf("schema test list is stale: longest kind %d < package pin %d", longest, len(domain.RunAssetKindCapabilityPackage))
	}
	migration := capabilityMigrationSQL(t)
	alter := regexp.MustCompile(`(?i)MODIFY\s+asset_kind\s+VARCHAR\((\d+)\)\s+NOT NULL`)
	match := alter.FindStringSubmatch(migration)
	if match == nil {
		t.Fatalf("migrations/051 does not widen run_asset_pins.asset_kind")
	}
	migrated, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatal(err)
	}
	if migrated < width || migrated < longest {
		t.Fatalf("migration asset_kind VARCHAR(%d) < model size:%d or kind length %d", migrated, width, longest)
	}
}

// One run may bind two agents to different versions of the same package, so
// the pin identity is (run, kind, asset, version). The old key silently kept
// only the first insert (INSERT IGNORE).
func TestRunAssetPinKeyDistinguishesPackageVersions(t *testing.T) {
	f, ok := reflect.TypeOf(runAssetPinRow{}).FieldByName("Version")
	if !ok {
		t.Fatal("runAssetPinRow has no Version field")
	}
	if !strings.Contains(f.Tag.Get("gorm"), "primaryKey") {
		t.Fatalf("run_asset_pins version is not part of the primary key: %s", f.Tag.Get("gorm"))
	}
	migration := capabilityMigrationSQL(t)
	key := regexp.MustCompile(`(?i)PRIMARY\s+KEY\s*\(\s*run_id\s*,\s*asset_kind\s*,\s*asset_id\s*,\s*version\s*\)`)
	if !key.MatchString(migration) {
		t.Fatalf("migrations/051 does not key run_asset_pins by (run_id, asset_kind, asset_id, version)")
	}
	if !regexp.MustCompile(`(?i)DROP\s+PRIMARY\s+KEY`).MatchString(migration) {
		t.Fatalf("migrations/051 does not replace the old run_asset_pins primary key")
	}
}

// capability_package_files.path is VARCHAR(512); validation must reject a
// longer path so sqlite tests cannot accept a row MySQL refuses.
func TestCapabilityPackagePathWidthFitsStoredColumn(t *testing.T) {
	width := gormFieldSize(t, capabilityPackageFileRow{}, "Path")
	if domain.CapabilityPackagePathMaxBytes > width {
		t.Fatalf("path validation allows %d bytes, column is %d", domain.CapabilityPackagePathMaxBytes, width)
	}
	migration := capabilityMigrationSQL(t)
	column := regexp.MustCompile(`(?i)path\s+VARCHAR\((\d+)\)`)
	match := column.FindStringSubmatch(migration)
	if match == nil {
		t.Fatal("migrations/051 has no capability_package_files.path column")
	}
	stored, err := strconv.Atoi(match[1])
	if err != nil {
		t.Fatal(err)
	}
	if stored < domain.CapabilityPackagePathMaxBytes || stored != width {
		t.Fatalf("migration path VARCHAR(%d) != model size:%d", stored, width)
	}
}

func capabilityMigrationSQL(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../migrations/051_capability_package.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		t.Fatal("migrations/051_capability_package.sql is empty")
	}
	return string(raw)
}

func TestCapabilityPackageIDFitsRunPinAssetID(t *testing.T) {
	idWidth := gormFieldSize(t, runAssetPinRow{}, "AssetID")
	if domain.MaxResourceIDLength > idWidth {
		t.Fatalf("package id allows %d runes, run_asset_pins.asset_id is %d", domain.MaxResourceIDLength, idWidth)
	}
}
