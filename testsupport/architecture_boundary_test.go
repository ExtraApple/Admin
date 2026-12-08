package testsupport

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var architectureAllowedInternalRoots = map[string]struct{}{
	"app":            {},
	"platform":       {},
	"identity":       {},
	"authorization":  {},
	"navigation":     {},
	"apimetadata":    {},
	"organization":   {},
	"dictionary":     {},
	"files":          {},
	"messaging":      {},
	"audit":          {},
	"routecatalog":   {},
	"apidoc":         {},
	"uploadsecurity": {},
}

var ginRouteRegistrationMethods = map[string]struct{}{
	"GET": {}, "POST": {}, "PUT": {}, "PATCH": {}, "DELETE": {},
	"HEAD": {}, "OPTIONS": {}, "Any": {}, "Match": {}, "Handle": {},
	"Static": {}, "StaticFile": {}, "StaticFS": {},
}

var architectureCoreForbiddenImports = []string{
	"github.com/gin-gonic/gin",
	"gorm.io/gorm",
	"github.com/redis/go-redis",
	"github.com/minio/minio-go",
	"/adapter",
	"/adapters",
	"/global",
}

func TestArchitectureInternalModuleInventorySkeleton(t *testing.T) {
	root := architectureRepositoryRoot(t)
	internalRoot := filepath.Join(root, "internal")
	entries, err := os.ReadDir(internalRoot)
	if os.IsNotExist(err) {
		t.Log("internal module tree is not created yet; inventory gate is armed")
		return
	}
	if err != nil {
		t.Fatalf("read internal module root: %v", err)
	}

	var unexpected []string
	for _, entry := range entries {
		if !entry.IsDir() {
			unexpected = append(unexpected, entry.Name())
			continue
		}
		if _, ok := architectureAllowedInternalRoots[entry.Name()]; !ok {
			unexpected = append(unexpected, entry.Name())
		}
	}
	sort.Strings(unexpected)
	if len(unexpected) > 0 {
		t.Fatalf("unexpected internal module roots: %v", unexpected)
	}
}

func TestArchitectureAppIsOnlyGinRouteRegistrationPointSkeleton(t *testing.T) {
	root := architectureRepositoryRoot(t)
	internalRoot := filepath.Join(root, "internal")
	_, err := os.Stat(internalRoot)
	if os.IsNotExist(err) {
		t.Log("internal module tree is not created yet; Gin registration gate is armed")
		return
	}
	if err != nil {
		t.Fatalf("stat internal module root: %v", err)
	}

	for _, path := range architectureProductionGoFiles(t, internalRoot) {
		if filepath.Base(filepath.Dir(path)) == "app" || filepath.Dir(path) == internalRoot {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if _, isRouteRegistration := ginRouteRegistrationMethods[selector.Sel.Name]; isRouteRegistration {
				t.Errorf("%s calls Gin route registration method %s outside internal/app", path, selector.Sel.Name)
			}
			return true
		})
	}
}

func TestArchitectureCoreLayersAvoidFrameworkAndAdapterImportsSkeleton(t *testing.T) {
	root := architectureRepositoryRoot(t)
	internalRoot := filepath.Join(root, "internal")
	_, err := os.Stat(internalRoot)
	if os.IsNotExist(err) {
		t.Log("internal module tree is not created yet; core dependency gate is armed")
		return
	}
	if err != nil {
		t.Fatalf("stat internal module root: %v", err)
	}

	for _, path := range architectureProductionGoFiles(t, internalRoot) {
		slashPath := filepath.ToSlash(path)
		if !strings.Contains(slashPath, "/domain/") && !strings.Contains(slashPath, "/application/") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports in %s: %v", path, err)
		}
		for _, importSpec := range file.Imports {
			importPath := strings.Trim(importSpec.Path.Value, "\"")
			for _, forbidden := range architectureCoreForbiddenImports {
				if strings.Contains(importPath, forbidden) {
					t.Errorf("%s imports forbidden core dependency %q", path, importPath)
				}
			}
		}
	}
}

func TestArchitectureProductionDoesNotUseLegacyGlobal(t *testing.T) {
	root := architectureRepositoryRoot(t)
	internalRoot := filepath.Join(root, "internal")
	if _, err := os.Stat(filepath.Join(internalRoot, "app", "legacyglobal")); err == nil {
		t.Fatal("internal/app/legacyglobal must be deleted after the module cutover")
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat legacyglobal Adapter: %v", err)
	}
	for _, path := range architectureProductionGoFiles(t, internalRoot) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports in %s: %v", path, err)
		}
		for _, importSpec := range file.Imports {
			importPath := strings.Trim(importSpec.Path.Value, "\"")
			if importPath == "admin/global" || importPath == "admin/internal/app/legacyglobal" {
				t.Errorf("%s imports retired global dependency %q", path, importPath)
			}
		}
	}
}

func TestArchitectureModulesDoNotImportForeignAdapters(t *testing.T) {
	root := architectureRepositoryRoot(t)
	internalRoot := filepath.Join(root, "internal")
	for _, path := range architectureProductionGoFiles(t, internalRoot) {
		relativePath, err := filepath.Rel(internalRoot, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		module := strings.Split(filepath.ToSlash(relativePath), "/")[0]
		if module == "app" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports in %s: %v", path, err)
		}
		for _, importSpec := range file.Imports {
			importPath := strings.Trim(importSpec.Path.Value, "\"")
			if importPath == "admin/internal/app" || strings.HasPrefix(importPath, "admin/internal/app/") {
				t.Errorf("%s imports App composition root", path)
			}
			const prefix = "admin/internal/"
			if !strings.HasPrefix(importPath, prefix) {
				continue
			}
			parts := strings.Split(strings.TrimPrefix(importPath, prefix), "/")
			if len(parts) > 2 && parts[0] != module && parts[1] == "adapters" {
				t.Errorf("%s imports foreign Adapter %q", path, importPath)
			}
		}
	}
}

func TestArchitectureAppOwnsCompositionMigrationAndSeed(t *testing.T) {
	root := architectureRepositoryRoot(t)
	buildCalls, ginConstructors, migrations, foundationCalls, finalizeCalls := 0, 0, 0, 0, 0
	for _, path := range architectureProductionGoFiles(t, root) {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			owner, _ := selector.X.(*ast.Ident)
			if relativePath == "main.go" && owner != nil && owner.Name == "app" && selector.Sel.Name == "BuildFromPath" {
				buildCalls++
			}
			if owner != nil && owner.Name == "gin" && selector.Sel.Name == "New" {
				ginConstructors++
				if relativePath != "internal/app/app.go" {
					t.Errorf("%s constructs a Gin engine outside App", relativePath)
				}
			}
			if selector.Sel.Name == "AutoMigrate" {
				migrations++
				if relativePath != "internal/app/migrate.go" {
					t.Errorf("%s invokes AutoMigrate outside App migration orchestration", relativePath)
				}
			}
			if owner != nil && owner.Name == "seeddata" && (selector.Sel.Name == "Foundation" || selector.Sel.Name == "Finalize") {
				if selector.Sel.Name == "Foundation" {
					foundationCalls++
				} else {
					finalizeCalls++
				}
				if relativePath != "internal/app/seed.go" {
					t.Errorf("%s invokes Seed phase outside App", relativePath)
				}
			}
			return true
		})
	}
	if buildCalls != 1 || ginConstructors != 1 || migrations != 1 || foundationCalls != 1 || finalizeCalls != 1 {
		t.Fatalf("entrypoint counts BuildFromPath/Gin/AutoMigrate/Foundation/Finalize = %d/%d/%d/%d/%d, want 1/1/1/1/1", buildCalls, ginConstructors, migrations, foundationCalls, finalizeCalls)
	}
}

func TestArchitectureSeedOrchestrationDoesNotWriteOwnedModels(t *testing.T) {
	root := architectureRepositoryRoot(t)
	seedRoot := filepath.Join(root, "internal", "app", "seeddata")
	entries, err := os.ReadDir(seedRoot)
	if os.IsNotExist(err) {
		t.Fatal("App Seed orchestration package is required")
	}
	if err != nil {
		t.Fatalf("read App Seed orchestration package: %v", err)
	}
	writeMethods := map[string]struct{}{"Create": {}, "Updates": {}, "Delete": {}, "Save": {}, "Model": {}, "First": {}, "Where": {}, "Pluck": {}}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(seedRoot, entry.Name())
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			owner, ok := selector.X.(*ast.Ident)
			if ok {
				if _, writes := writeMethods[selector.Sel.Name]; writes && owner.Name == "tx" {
					t.Errorf("%s writes owned persistence model through tx.%s; delegate to module Seed capability", path, selector.Sel.Name)
				}
			}
			return true
		})
	}
}

func TestArchitectureAppDoesNotDirectlyQueryOrWriteBusinessTables(t *testing.T) {
	root := architectureRepositoryRoot(t)
	appRoot := filepath.Join(root, "internal", "app")
	for _, path := range architectureProductionGoFiles(t, appRoot) {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", relativePath, err)
		}
		violations, err := architectureAppDirectDBViolations(relativePath, source)
		if err != nil {
			t.Fatalf("parse %s: %v", relativePath, err)
		}
		for _, violation := range violations {
			t.Error(violation)
		}
	}
}

func TestArchitectureAppDirectDBViolationDetection(t *testing.T) {
	tests := []struct {
		name          string
		relativePath  string
		source        string
		wantViolation string
	}{
		{
			name:         "seeddata direct tx.Create",
			relativePath: "internal/app/seeddata/seed.go",
			source: `package seeddata
import "gorm.io/gorm"
func f(tx *gorm.DB) { tx.Create(&struct{}{}) }`,
			wantViolation: "Create",
		},
		{
			name:         "seed chained Where and Find",
			relativePath: "internal/app/seed.go",
			source: `package app
import ("context"; "gorm.io/gorm")
func f(ctx context.Context, db *gorm.DB) { var x int; db.WithContext(ctx).Unscoped().Where("id = ?", 1).Find(&x) }`,
			wantViolation: "Where",
		},
		{
			name:         "migrate direct Model Update",
			relativePath: "internal/app/migrate.go",
			source: `package app
import "gorm.io/gorm"
func f(db *gorm.DB) { db.Model(&struct{}{}).Update("status", 1) }`,
			wantViolation: "Model",
		},
		{
			name:         "migrate direct Migrator",
			relativePath: "internal/app/migrate.go",
			source: `package app
import "gorm.io/gorm"
func f(db *gorm.DB) { _ = db.Migrator().HasTable("files") }`,
			wantViolation: "Migrator",
		},
		{
			name:         "migrate direct Table and Exec",
			relativePath: "internal/app/migrate.go",
			source: `package app
import "gorm.io/gorm"
func f(db *gorm.DB) { db.Exec("UPDATE files SET purpose = 'x'") }`,
			wantViolation: "Exec",
		},
		{
			name:         "migrate non-version Raw SQL",
			relativePath: "internal/app/migrate.go",
			source: `package app
import "gorm.io/gorm"
func f(db *gorm.DB) { db.Raw("SELECT * FROM users") }`,
			wantViolation: "Raw",
		},
		{
			name:         "composition file aliased resources.DB Pluck",
			relativePath: "internal/app/authorization.go",
			source: `package app
type res struct { DB any }
func f(resources res) { q := resources.DB; q.Pluck("id", nil) }`,
			wantViolation: "Pluck",
		},
		{
			name:         "allowed migrate version probe and AutoMigrate",
			relativePath: "internal/app/migrate.go",
			source: `package app
import "gorm.io/gorm"
func f(db *gorm.DB) { var v string; _ = db.Raw("SELECT VERSION()").Scan(&v).Error; _ = db.AutoMigrate(&struct{}{}) }`,
		},
		{
			name:         "allowed seed transaction boundary",
			relativePath: "internal/app/seed.go",
			source: `package app
import ("context"; "gorm.io/gorm")
func f(ctx context.Context, db *gorm.DB) error { return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { _ = tx; return nil }) }`,
		},
		{
			name:         "allowed build connection handle",
			relativePath: "internal/app/build.go",
			source: `package app
import platformdatabase "admin/internal/platform/database"
func f() { db, _ := platformdatabase.OpenMySQL(nil, nil); sqlDB, _ := db.DB(); _ = sqlDB.Close() }`,
		},
		{
			name:         "allowed non-DB service method named Delete",
			relativePath: "internal/app/files.go",
			source: `package app
type svc interface{ Delete(uint) error }
func f(service svc) error { return service.Delete(1) }`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			violations, err := architectureAppDirectDBViolations(test.relativePath, []byte(test.source))
			if err != nil {
				t.Fatalf("parse fixture: %v", err)
			}
			if test.wantViolation == "" {
				if len(violations) != 0 {
					t.Fatalf("unexpected violations: %v", violations)
				}
				return
			}
			matched := false
			for _, violation := range violations {
				if strings.Contains(violation, test.wantViolation) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("violations = %v, want match for %q", violations, test.wantViolation)
			}
		})
	}
}

func TestArchitectureProductionDoesNotDiscoverGinRoutes(t *testing.T) {
	root := architectureRepositoryRoot(t)
	for _, path := range architectureProductionGoFiles(t, root) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Routes" {
				return true
			}
			owner, _ := selector.X.(*ast.Ident)
			if owner != nil && (owner.Name == "engine" || owner.Name == "router" || owner.Name == "ginEngine" || owner.Name == "ginRouter") {
				t.Errorf("%s discovers business routes from Gin Engine; use Route Catalog Snapshot", path)
			}
			return true
		})
	}
}
func TestArchitectureFullIdentityCompositionDoesNotRetainDirectory(t *testing.T) {
	root := architectureRepositoryRoot(t)
	path := filepath.Join(root, "internal", "app", "identity.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse internal/app/identity.go: %v", err)
	}
	ast.Inspect(file, func(node ast.Node) bool {
		typeSpec, ok := node.(*ast.TypeSpec)
		if !ok || typeSpec.Name.Name != "identityComposition" {
			return true
		}
		fields, ok := typeSpec.Type.(*ast.StructType)
		if !ok {
			t.Fatal("identityComposition must remain a struct")
		}
		for _, field := range fields.Fields.List {
			for _, name := range field.Names {
				if name.Name == "directory" {
					t.Error("identityComposition must not retain Identity Directory; identityCore owns the shared instance")
				}
			}
		}
		return false
	})
}
func TestArchitectureIdentityImportClassification(t *testing.T) {
	tests := []struct {
		name         string
		relativePath string
		importPath   string
		wantAllowed  bool
	}{
		{name: "Identity composition may construct GORM Adapter", relativePath: "internal/app/identity.go", importPath: "admin/internal/identity/adapters/gorm", wantAllowed: true},
		{name: "Identity avatar composition may construct Object Storage Adapter", relativePath: "internal/app/identity_avatar.go", importPath: "admin/internal/identity/adapters/objectstorage", wantAllowed: true},
		{name: "App root may expose Identity HTTP Adapter", relativePath: "internal/app/app.go", importPath: "admin/internal/identity/adapters/http", wantAllowed: true},
		{name: "migration may collect Identity model", relativePath: "internal/app/migrate.go", importPath: "admin/internal/identity", wantAllowed: true},
		{name: "migration may invoke Identity PostMigrate Adapter", relativePath: "internal/app/migrate.go", importPath: "admin/internal/identity/adapters/gorm", wantAllowed: true},
		{name: "Seed orchestration may invoke Identity Seed Adapter", relativePath: "internal/app/seeddata/seed.go", importPath: "admin/internal/identity/adapters/gorm", wantAllowed: true},
		{name: "cross-module composition may use Identity Application", relativePath: "internal/app/authorization.go", importPath: "admin/internal/identity/application", wantAllowed: true},
		{name: "cross-module composition may use Identity public value", relativePath: "internal/app/organization.go", importPath: "admin/internal/identity/domain", wantAllowed: true},
		{name: "Authorization composition may not import Identity model", relativePath: "internal/app/authorization.go", importPath: "admin/internal/identity", wantAllowed: false},
		{name: "Navigation composition may not import Identity GORM Adapter", relativePath: "internal/app/navigation.go", importPath: "admin/internal/identity/adapters/gorm", wantAllowed: false},
		{name: "App root may not import Identity persistence Adapter", relativePath: "internal/app/app.go", importPath: "admin/internal/identity/adapters/gorm", wantAllowed: false},
		{name: "path prefix cannot bypass Adapter guard", relativePath: "internal/app/organization.go", importPath: "admin/internal/identity/adapters/gorm/internalquery", wantAllowed: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := architectureIdentityImportAllowed(test.relativePath, test.importPath); got != test.wantAllowed {
				t.Fatalf("architectureIdentityImportAllowed(%q, %q) = %v, want %v", test.relativePath, test.importPath, got, test.wantAllowed)
			}
		})
	}
}

func TestArchitectureIdentityPolicyLiteralClassification(t *testing.T) {
	tests := []struct {
		relativePath string
		literal      string
		wantAllowed  bool
	}{
		{relativePath: "internal/app/migrate.go", literal: "avatar_object_name", wantAllowed: false},
		{relativePath: "internal/app/migrate.go", literal: "avatar_validation_status", wantAllowed: false},
		{relativePath: "internal/app/authorization.go", literal: "avatar_validation_status", wantAllowed: false},
		{relativePath: "internal/app/organization.go", literal: "TrustedAvatarObjectName", wantAllowed: false},
		{relativePath: "internal/app/navigation.go", literal: "/api/avatars/", wantAllowed: false},
	}
	for _, test := range tests {
		if got := architectureIdentityPolicyLiteralAllowed(test.relativePath, test.literal); got != test.wantAllowed {
			t.Errorf("architectureIdentityPolicyLiteralAllowed(%q, %q) = %v, want %v", test.relativePath, test.literal, got, test.wantAllowed)
		}
	}
}

func TestArchitectureAppUserConsumersUseIdentityDirectory(t *testing.T) {
	root := architectureRepositoryRoot(t)
	appRoot := filepath.Join(root, "internal", "app")
	for _, path := range architectureProductionGoFiles(t, appRoot) {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", relativePath, err)
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", relativePath, err)
		}
		for _, imported := range file.Imports {
			importPath := strings.Trim(imported.Path.Value, `"`)
			if !architectureIdentityImportAllowed(relativePath, importPath) {
				t.Errorf("%s imports forbidden Identity dependency %q; inject an Application Contract instead", relativePath, importPath)
			}
		}
		text := string(source)
		for _, forbidden := range []string{"avatar_object_name", "avatar_validation_status", "TrustedAvatarObjectName", "/api/avatars/"} {
			if strings.Contains(text, forbidden) && !architectureIdentityPolicyLiteralAllowed(relativePath, forbidden) {
				t.Errorf("%s duplicates Identity avatar policy via %q", relativePath, forbidden)
			}
		}
	}
}

func TestArchitectureIdentityHTTPDoesNotQueryUserDirectory(t *testing.T) {
	root := architectureRepositoryRoot(t)
	httpRoot := filepath.Join(root, "internal", "identity", "adapters", "http")
	for _, path := range architectureProductionGoFiles(t, httpRoot) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if selector.Sel.Name == "ListUsersByIDs" || selector.Sel.Name == "ListUserIDs" {
				t.Errorf("%s queries UserDirectory through %s; Identity HTTP must use existing Application results", path, selector.Sel.Name)
			}
			return true
		})
	}
}

func TestArchitectureProductionDoesNotAddTopLevelBusinessPackagesSkeleton(t *testing.T) {
	root := architectureRepositoryRoot(t)
	for _, name := range []string{"roles", "permissions", "menus", "buttons"} {
		if _, err := os.Stat(filepath.Join(root, "internal", name)); err == nil {
			t.Fatalf("internal/%s must not become a first-level business module", name)
		} else if !os.IsNotExist(err) {
			t.Fatalf("stat internal/%s: %v", name, err)
		}
	}
}

func TestArchitectureRetiredTopLevelPackagesAreAbsent(t *testing.T) {
	root := architectureRepositoryRoot(t)
	for _, name := range []string{"handler", "service", "dto", "model", "router", "middleware", "utils", "global"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			t.Errorf("retired top-level package %s still exists", name)
		} else if !os.IsNotExist(err) {
			t.Fatalf("stat retired package %s: %v", name, err)
		}
	}
}

// architectureWiringAnnotation is the only accepted dependency wiring
// annotation form: an exact marker plus a required explanation of what breaks
// when the field is missing. Typos and bare markers must fail loudly.
var architectureWiringAnnotation = regexp.MustCompile(`^// wiring: (required|optional) —— .+$`)

type architectureDependencyField struct {
	Owner string
	Name  string
	Level string
}

func TestArchitectureDeclaredDependenciesAreWired(t *testing.T) {
	root := architectureRepositoryRoot(t)
	fields := architectureDependencyFields(t, root)
	if len(fields) == 0 {
		t.Fatal("no Dependencies struct with wiring annotations found under internal/")
	}
	assigned := architectureAssignedDependencyFields(t, root)
	if len(assigned) == 0 {
		t.Fatal("no Dependencies composite literal found in internal/app")
	}
	for _, field := range fields {
		if field.Level != "required" {
			continue
		}
		if _, ok := assigned[field.Owner+"."+field.Name]; !ok {
			t.Errorf("%s.%s is declared required but never assigned in internal/app", field.Owner, field.Name)
		}
	}
}

func architectureDependencyFields(t *testing.T, root string) []architectureDependencyField {
	t.Helper()
	var fields []architectureDependencyField
	for _, path := range architectureProductionGoFiles(t, filepath.Join(root, "internal")) {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		owner := architectureDependencyOwner(relativePath)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, declaration := range file.Decls {
			generic, ok := declaration.(*ast.GenDecl)
			if !ok || generic.Tok != token.TYPE {
				continue
			}
			for _, specification := range generic.Specs {
				typeSpec, ok := specification.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if typeSpec.Assign.IsValid() && architectureDependencyTypeName(typeSpec.Type) == "Dependencies" {
					t.Errorf("%s declares the type alias %s = Dependencies, which bypasses the wiring guardrail", relativePath, typeSpec.Name.Name)
					continue
				}
				if typeSpec.Name.Name != "Dependencies" {
					continue
				}
				structType, ok := typeSpec.Type.(*ast.StructType)
				if !ok {
					t.Errorf("%s declares Dependencies as a non-struct type", relativePath)
					continue
				}
				for _, structField := range structType.Fields.List {
					names := architectureDependencyFieldNames(structField)
					level, ok := architectureWiringLevel(structField)
					if !ok {
						t.Errorf("%s: Dependencies field %s needs an exact `// wiring: required —— <consequence>` or `// wiring: optional —— <fallback>` annotation",
							relativePath, strings.Join(names, ", "))
						continue
					}
					for _, name := range names {
						fields = append(fields, architectureDependencyField{Owner: owner, Name: name, Level: level})
					}
				}
			}
		}
	}
	return fields
}

func architectureAssignedDependencyFields(t *testing.T, root string) map[string]struct{} {
	t.Helper()
	assigned := map[string]struct{}{}
	for _, path := range architectureProductionGoFiles(t, filepath.Join(root, "internal", "app")) {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		relativePath = filepath.ToSlash(relativePath)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		importPaths := architectureImportPaths(file)
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.CompositeLit)
			if !ok {
				return true
			}
			selector, ok := literal.Type.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Dependencies" {
				return true
			}
			alias, ok := selector.X.(*ast.Ident)
			if !ok {
				return true
			}
			importPath, ok := importPaths[alias.Name]
			if !ok {
				t.Errorf("%s: cannot resolve the package of the %s.Dependencies literal", relativePath, alias.Name)
				return true
			}
			for _, element := range literal.Elts {
				key, ok := element.(*ast.KeyValueExpr)
				if !ok {
					t.Errorf("%s: Dependencies literal uses positional values, so the wiring guardrail cannot match field names", relativePath)
					return false
				}
				name, ok := key.Key.(*ast.Ident)
				if !ok {
					continue
				}
				assigned[importPath+"."+name.Name] = struct{}{}
			}
			return true
		})
	}
	return assigned
}

func architectureWiringLevel(field *ast.Field) (string, bool) {
	if field.Doc == nil {
		return "", false
	}
	level := ""
	for _, comment := range field.Doc.List {
		text := strings.TrimRight(comment.Text, " \t")
		if !strings.Contains(text, "wiring") {
			continue
		}
		match := architectureWiringAnnotation.FindStringSubmatch(text)
		if match == nil || level != "" {
			return "", false
		}
		level = match[1]
	}
	return level, level != ""
}

func architectureDependencyFieldNames(field *ast.Field) []string {
	if len(field.Names) == 0 {
		return []string{"<embedded>"}
	}
	names := make([]string, 0, len(field.Names))
	for _, name := range field.Names {
		names = append(names, name.Name)
	}
	return names
}

func architectureDependencyTypeName(expression ast.Expr) string {
	switch typed := expression.(type) {
	case *ast.Ident:
		return typed.Name
	case *ast.SelectorExpr:
		return typed.Sel.Name
	}
	return ""
}

func architectureDependencyOwner(relativePath string) string {
	directory := filepath.ToSlash(filepath.Dir(relativePath))
	if directory == "." {
		return "admin"
	}
	return "admin/" + directory
}

func architectureImportPaths(file *ast.File) map[string]string {
	importPaths := map[string]string{}
	for _, specification := range file.Imports {
		path, err := strconv.Unquote(specification.Path.Value)
		if err != nil {
			continue
		}
		name := path
		if index := strings.LastIndex(path, "/"); index >= 0 {
			name = path[index+1:]
		}
		if specification.Name != nil {
			if specification.Name.Name == "_" || specification.Name.Name == "." {
				continue
			}
			name = specification.Name.Name
		}
		importPaths[name] = path
	}
	return importPaths
}

func architectureIdentityPolicyLiteralAllowed(relativePath, literal string) bool {
	return false
}

func architectureIdentityImportAllowed(relativePath, importPath string) bool {
	const identityRoot = "admin/internal/identity"
	if importPath != identityRoot && !strings.HasPrefix(importPath, identityRoot+"/") {
		return true
	}
	if importPath == identityRoot+"/application" || importPath == identityRoot+"/domain" {
		return true
	}
	relativePath = filepath.ToSlash(relativePath)
	switch relativePath {
	case "internal/app/identity.go", "internal/app/identity_avatar.go":
		return true
	case "internal/app/app.go":
		return importPath == identityRoot+"/adapters/http"
	case "internal/app/migrate.go":
		return importPath == identityRoot || importPath == identityRoot+"/adapters/gorm"
	}
	if strings.HasPrefix(relativePath, "internal/app/seeddata/") {
		return importPath == identityRoot+"/adapters/gorm"
	}
	return false
}

var architectureAppForbiddenDBMethods = map[string]struct{}{
	"Model":         {},
	"Table":         {},
	"Create":        {},
	"Save":          {},
	"Updates":       {},
	"Update":        {},
	"UpdateColumn":  {},
	"UpdateColumns": {},
	"Delete":        {},
	"First":         {},
	"Find":          {},
	"Take":          {},
	"Last":          {},
	"Where":         {},
	"Pluck":         {},
	"Count":         {},
	"Exec":          {},
	"Migrator":      {},
	"Raw":           {},
}

func architectureAppDirectDBViolations(relativePath string, source []byte) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), relativePath, source, 0)
	if err != nil {
		return nil, err
	}
	gormAliases := map[string]struct{}{}
	dbOpeners := map[string]struct{}{}
	for _, specification := range file.Imports {
		importPath, unquoteErr := strconv.Unquote(specification.Path.Value)
		if unquoteErr != nil {
			continue
		}
		alias := importPath
		if index := strings.LastIndex(importPath, "/"); index >= 0 {
			alias = importPath[index+1:]
		}
		if specification.Name != nil && specification.Name.Name != "_" && specification.Name.Name != "." {
			alias = specification.Name.Name
		}
		if importPath == "gorm.io/gorm" {
			gormAliases[alias] = struct{}{}
		}
		if importPath == "admin/internal/platform/database" {
			dbOpeners[alias] = struct{}{}
		}
	}

	dbFieldNames := map[string]struct{}{"DB": {}}
	dbIdents := map[string]struct{}{}
	ast.Inspect(file, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncType:
			if typed.Params != nil {
				for _, field := range typed.Params.List {
					if architectureIsGormDBType(field.Type, gormAliases) {
						for _, name := range field.Names {
							dbIdents[name.Name] = struct{}{}
						}
					}
				}
			}
		case *ast.FuncDecl:
			if typed.Recv != nil {
				for _, field := range typed.Recv.List {
					if architectureIsGormDBType(field.Type, gormAliases) {
						for _, name := range field.Names {
							dbIdents[name.Name] = struct{}{}
						}
					}
				}
			}
		case *ast.StructType:
			if typed.Fields != nil {
				for _, field := range typed.Fields.List {
					if architectureIsGormDBType(field.Type, gormAliases) {
						for _, name := range field.Names {
							dbFieldNames[name.Name] = struct{}{}
						}
					}
				}
			}
		case *ast.ValueSpec:
			if architectureIsGormDBType(typed.Type, gormAliases) {
				for _, name := range typed.Names {
					dbIdents[name.Name] = struct{}{}
				}
			}
		}
		return true
	})

	for changed := true; changed; {
		changed = false
		ast.Inspect(file, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.AssignStmt:
				for index, lhs := range typed.Lhs {
					ident, ok := lhs.(*ast.Ident)
					if !ok || ident.Name == "_" {
						continue
					}
					var rhs ast.Expr
					if index < len(typed.Rhs) {
						rhs = typed.Rhs[index]
					} else if index == 0 && len(typed.Rhs) == 1 {
						rhs = typed.Rhs[0]
					}
					if rhs != nil && architectureIsDBExpr(rhs, dbIdents, dbFieldNames, gormAliases, dbOpeners) {
						if _, exists := dbIdents[ident.Name]; !exists {
							dbIdents[ident.Name] = struct{}{}
							changed = true
						}
					}
				}
			case *ast.ValueSpec:
				for index, name := range typed.Names {
					if name.Name == "_" || index >= len(typed.Values) {
						continue
					}
					if architectureIsDBExpr(typed.Values[index], dbIdents, dbFieldNames, gormAliases, dbOpeners) {
						if _, exists := dbIdents[name.Name]; !exists {
							dbIdents[name.Name] = struct{}{}
							changed = true
						}
					}
				}
			}
			return true
		})
	}

	var violations []string
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if _, forbidden := architectureAppForbiddenDBMethods[selector.Sel.Name]; !forbidden {
			return true
		}
		if !architectureIsDBExpr(selector.X, dbIdents, dbFieldNames, gormAliases, dbOpeners) {
			return true
		}
		if architectureAppDBCallAllowed(relativePath, call, selector) {
			return true
		}
		violations = append(violations, fmt.Sprintf("%s directly accesses business tables via .%s(); delegate data evolution and persistence to the owning module", relativePath, selector.Sel.Name))
		return true
	})
	return violations, nil
}

func architectureIsGormDBType(expr ast.Expr, gormAliases map[string]struct{}) bool {
	star, ok := expr.(*ast.StarExpr)
	if !ok {
		return false
	}
	selector, ok := star.X.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "DB" {
		return false
	}
	ident, ok := selector.X.(*ast.Ident)
	if !ok {
		return false
	}
	_, exists := gormAliases[ident.Name]
	return exists
}

func architectureIsDBExpr(expr ast.Expr, dbIdents, dbFieldNames, gormAliases, dbOpeners map[string]struct{}) bool {
	switch typed := expr.(type) {
	case *ast.ParenExpr:
		return architectureIsDBExpr(typed.X, dbIdents, dbFieldNames, gormAliases, dbOpeners)
	case *ast.Ident:
		_, ok := dbIdents[typed.Name]
		return ok
	case *ast.SelectorExpr:
		_, ok := dbFieldNames[typed.Sel.Name]
		return ok
	case *ast.CallExpr:
		selector, ok := typed.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if ident, ok := selector.X.(*ast.Ident); ok {
			if _, isGorm := gormAliases[ident.Name]; isGorm && selector.Sel.Name == "Open" {
				return true
			}
			if _, isOpener := dbOpeners[ident.Name]; isOpener && (selector.Sel.Name == "OpenMySQL" || selector.Sel.Name == "FromContext") {
				return true
			}
		}
		if selector.Sel.Name == "DB" {
			return false
		}
		return architectureIsDBExpr(selector.X, dbIdents, dbFieldNames, gormAliases, dbOpeners)
	default:
		return false
	}
}

func architectureAppDBCallAllowed(relativePath string, call *ast.CallExpr, selector *ast.SelectorExpr) bool {
	if filepath.ToSlash(relativePath) == "internal/app/migrate.go" && selector.Sel.Name == "Raw" && len(call.Args) == 1 {
		if literal, ok := call.Args[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
			if unquoted, err := strconv.Unquote(literal.Value); err == nil && strings.EqualFold(strings.TrimSpace(unquoted), "SELECT VERSION()") {
				return true
			}
		}
	}
	return false
}

func architectureRepositoryRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve architecture test path")
	}
	return filepath.Dir(filepath.Dir(currentFile))
}

func architectureProductionGoFiles(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) == ".go" && !strings.HasSuffix(path, "_test.go") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk architecture production files: %v", err)
	}
	sort.Strings(paths)
	return paths
}

const (
	architectureMaxFunctionNameLength       = 24
	architectureMaxExemptFunctionNameLength = 28
)

var architectureLongFunctionNameAllowlist = map[string]string{
	"internal/messaging/adapters/rabbitmq/recording_failure_router.go:NewRecordingFailureRouter": "matches exported domain type RecordingFailureRouter",
	"internal/messaging/adapters/redis/refresh_stream.go:NewRefreshStreamPublisher":              "matches exported domain type RefreshStreamPublisher",
	"internal/messaging/application/websocket_ticket.go:NewWebSocketTicketService":               "matches exported domain type WebSocketTicketService",
	"internal/platform/httpresponse/response.go:MethodNotAllowedDefinition":                      "matches exported httpresponse.ErrorDefinition convention",
}

func TestArchitectureProductionFunctionNameLength(t *testing.T) {
	root := architectureRepositoryRoot(t)
	paths := architectureProductionGoFiles(t, filepath.Join(root, "internal"))
	mainFile := filepath.Join(root, "main.go")
	if _, err := os.Stat(mainFile); err == nil {
		paths = append(paths, mainFile)
	}
	files := make(map[string][]byte, len(paths))
	for _, path := range paths {
		relativePath, err := filepath.Rel(root, path)
		if err != nil {
			t.Fatalf("resolve relative path for %s: %v", path, err)
		}
		source, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", relativePath, err)
		}
		files[filepath.ToSlash(relativePath)] = source
	}
	violations, err := architectureProductionFunctionNameLengthViolations(files, architectureLongFunctionNameAllowlist)
	if err != nil {
		t.Fatalf("scan production function names: %v", err)
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}

func TestArchitectureProductionFunctionNameLengthDetection(t *testing.T) {
	tests := []struct {
		name          string
		files         map[string][]byte
		allowlist     map[string]string
		wantViolation string
	}{
		{
			name: "names within 24 chars and valid allowlist pass",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
type VeryLongEmbeddedInterfaceName interface{}
type Store interface {
	VeryLongEmbeddedInterfaceName
	ExactlyTwentyFourCharFn1()
}
type Svc struct{}
func (Svc) ExactlyTwentyFourCharFn2() {}
func NewWebSocketTicketService() {}
`),
			},
			allowlist: map[string]string{
				"internal/sample/service.go:NewWebSocketTicketService": "matches exported domain type WebSocketTicketService",
			},
		},
		{
			name: "unexempted long top-level function rejected",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
func TwentyFiveCharFunctionNam() {}
`),
			},
			wantViolation: "internal/sample/service.go:2 TwentyFiveCharFunctionNam (len=25 > 24)",
		},
		{
			name: "unexempted long receiver method rejected",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
type Svc struct{}
func (Svc) TwentyFiveCharMethodNameX() {}
`),
			},
			wantViolation: "internal/sample/service.go:3 TwentyFiveCharMethodNameX (len=25 > 24)",
		},
		{
			name: "unexempted long interface method rejected",
			files: map[string][]byte{
				"internal/sample/contracts.go": []byte(`package sample
type Store interface {
	TwentyFiveCharIfaceMethod()
}
`),
			},
			wantViolation: "internal/sample/contracts.go:3 TwentyFiveCharIfaceMethod (len=25 > 24)",
		},
		{
			name: "exempted entry exceeding 28 chars rejected",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
func TwentyNineCharExemptedFuncXYZ() {}
`),
			},
			allowlist: map[string]string{
				"internal/sample/service.go:TwentyNineCharExemptedFuncXYZ": "too long even for allowlist",
			},
			wantViolation: "exceeds exempt limit (len=29 > 28)",
		},
		{
			name: "allowlist entry with empty reason rejected",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
func NewWebSocketTicketService() {}
`),
			},
			allowlist: map[string]string{
				"internal/sample/service.go:NewWebSocketTicketService": "   ",
			},
			wantViolation: "allowlist entry requires a non-empty reason",
		},
		{
			name: "stale allowlist entry rejected",
			files: map[string][]byte{
				"internal/sample/service.go": []byte(`package sample
func ShortName() {}
`),
			},
			allowlist: map[string]string{
				"internal/sample/service.go:RemovedLongFunctionSymbol": "stale",
			},
			wantViolation: "stale architectureLongFunctionNameAllowlist entry: internal/sample/service.go:RemovedLongFunctionSymbol",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			violations, err := architectureProductionFunctionNameLengthViolations(tc.files, tc.allowlist)
			if err != nil {
				t.Fatalf("parse fixture: %v", err)
			}
			if tc.wantViolation == "" {
				if len(violations) != 0 {
					t.Fatalf("unexpected violations: %v", violations)
				}
				return
			}
			for _, violation := range violations {
				if strings.Contains(violation, tc.wantViolation) {
					return
				}
			}
			t.Fatalf("violations = %v, want substring %q", violations, tc.wantViolation)
		})
	}
}

func architectureProductionFunctionNameLengthViolations(files map[string][]byte, allowlist map[string]string) ([]string, error) {
	paths := make([]string, 0, len(files))
	for relativePath := range files {
		paths = append(paths, relativePath)
	}
	sort.Strings(paths)

	var violations []string
	seenAllowlist := make(map[string]struct{}, len(allowlist))
	checkSymbol := func(relativePath string, line int, name string) {
		if len(name) <= architectureMaxFunctionNameLength {
			return
		}
		key := relativePath + ":" + name
		reason, allowed := allowlist[key]
		if !allowed {
			violations = append(violations, fmt.Sprintf("%s:%d %s (len=%d > %d)", relativePath, line, name, len(name), architectureMaxFunctionNameLength))
			return
		}
		seenAllowlist[key] = struct{}{}
		if strings.TrimSpace(reason) == "" {
			violations = append(violations, fmt.Sprintf("%s:%d %s allowlist entry requires a non-empty reason", relativePath, line, name))
		}
		if len(name) > architectureMaxExemptFunctionNameLength {
			violations = append(violations, fmt.Sprintf("%s:%d %s exceeds exempt limit (len=%d > %d)", relativePath, line, name, len(name), architectureMaxExemptFunctionNameLength))
		}
	}

	for _, relativePath := range paths {
		fileSet := token.NewFileSet()
		parsed, err := parser.ParseFile(fileSet, relativePath, files[relativePath], 0)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", relativePath, err)
		}
		ast.Inspect(parsed, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.FuncDecl:
				if typed.Name != nil {
					checkSymbol(relativePath, fileSet.Position(typed.Name.Pos()).Line, typed.Name.Name)
				}
			case *ast.InterfaceType:
				if typed.Methods == nil {
					return true
				}
				for _, field := range typed.Methods.List {
					for _, ident := range field.Names {
						checkSymbol(relativePath, fileSet.Position(ident.Pos()).Line, ident.Name)
					}
				}
			}
			return true
		})
	}

	allowKeys := make([]string, 0, len(allowlist))
	for key := range allowlist {
		allowKeys = append(allowKeys, key)
	}
	sort.Strings(allowKeys)
	for _, key := range allowKeys {
		if _, ok := seenAllowlist[key]; !ok {
			violations = append(violations, fmt.Sprintf("stale architectureLongFunctionNameAllowlist entry: %s", key))
		}
	}
	return violations, nil
}
