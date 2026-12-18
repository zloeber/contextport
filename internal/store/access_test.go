package store

import "testing"

func TestLegacyScopeKeepsReadProposeAndApply(t *testing.T) {
	read := Capability{Scope: "read"}
	if !read.Allows("read") || read.Allows("propose") || read.Allows("apply") {
		t.Fatalf("read permissions = %#v", read.PermissionList())
	}
	propose := Capability{Scope: "propose"}
	if !propose.Allows("read") || !propose.Allows("propose") || !propose.Allows("inspect_proposals") || propose.Allows("apply") {
		t.Fatalf("propose permissions = %#v", propose.PermissionList())
	}
	apply := Capability{Scope: "apply"}
	if !apply.Allows("apply") || !apply.Allows("propose") || !apply.Allows("read") {
		t.Fatalf("apply permissions = %#v", apply.PermissionList())
	}
}

func TestExplicitPermissionsDoNotInheritScope(t *testing.T) {
	stored, scope, err := NormalizePermissions([]string{"propose"})
	if err != nil {
		t.Fatal(err)
	}
	cap := Capability{Scope: scope, Permissions: stored}
	if cap.Allows("read") || cap.Allows("apply") || !cap.Allows("propose") {
		t.Fatalf("explicit propose = %#v scope %s", cap.PermissionList(), scope)
	}
	if _, _, err := NormalizePermissions(nil); err == nil {
		t.Fatal("empty permissions were accepted")
	}
	if _, _, err := NormalizePermissions([]string{"admin"}); err == nil {
		t.Fatal("unknown permission was accepted")
	}
}

func TestPathRestrictionsNarrowAndRejectEscape(t *testing.T) {
	stored, err := NormalizePrefixes([]string{"docs", "README.md"})
	if err != nil {
		t.Fatal(err)
	}
	cap := Capability{PathPrefixes: stored}
	if !cap.AllowsPath("docs/guide.md") || !cap.AllowsPath("README.md") || cap.AllowsPath("notes/a.go") {
		t.Fatalf("prefixes = %#v", cap.PrefixList())
	}
	if !cap.Shows("docs", true) || cap.Shows("notes", true) {
		t.Fatal("directory visibility did not follow the restriction")
	}
	if _, err := NormalizePrefixes([]string{"../secret"}); err == nil {
		t.Fatal("traversal prefix was accepted")
	}
	if _, err := NormalizePrefixes([]string{"/etc/passwd"}); err == nil {
		t.Fatal("absolute prefix was accepted")
	}
	open := Capability{}
	if !open.AllowsPath("notes/a.go") {
		t.Fatal("empty restrictions did not allow a workspace path")
	}
}
