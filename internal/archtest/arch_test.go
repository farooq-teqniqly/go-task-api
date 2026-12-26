// Package archtest_test enforces the architecture's import rules as tests.
package archtest_test

import (
	"testing"

	archunit "github.com/LukasNiessen/ArchUnitGo"
)

func TestDomain_HasNoImportOfInfrastructure(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/domain/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/*/infrastructure/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestDomain_HasNoImportOfCmd(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/domain/**").
		ShouldNot().
		DependOnFiles().
		InFolder("cmd/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestDomain_HasNoImportOfHTTPOrSQL(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/domain/**").
		ShouldNot().
		DependOnExternalModules().
		Matching("net/http").
		Matching("database/sql")

	archunit.AssertPasses(t, rule, nil)
}

func TestDomain_HasNoImportOfThirdPartyModule(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/domain/**").
		ShouldNot().
		DependOnExternalModules().
		Matching("*.*/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestSharedKernel_HasNoImportOfThirdPartyModule(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/shared_kernel/**").
		ShouldNot().
		DependOnExternalModules().
		Matching("*.*/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestTaskManagement_HasNoImportOfUserManagement(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/task_management/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/user_management/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestUserManagement_HasNoImportOfTaskManagement(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/user_management/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/task_management/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestHTTPAdapter_HasNoImportOfInMemoryAdapter(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/infrastructure/http/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/*/infrastructure/in_memory/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestHTTPAdapter_HasNoImportOfPostgresAdapter(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/*/infrastructure/http/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/*/infrastructure/postgres/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestInternal_HasNoImportOfTestSupport(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("internal/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/testsupport/**")

	archunit.AssertPasses(t, rule, nil)
}

func TestCmd_HasNoImportOfTestSupport(t *testing.T) {
	t.Parallel()

	rule := archunit.ProjectFiles(nil).
		InFolder("cmd/**").
		ShouldNot().
		DependOnFiles().
		InFolder("internal/testsupport/**")

	archunit.AssertPasses(t, rule, nil)
}
