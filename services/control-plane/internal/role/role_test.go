package role

import "testing"

func TestPermissionFormat(t *testing.T) {
	for perm, ok := range map[string]bool{
		"sales:read": true, "sales:approve": true, "zones:sub_tree:move": true,
		"sales": false, "Sales:read": false, "sales:": false, ":read": false,
		"sales read": false, "*": false, "sales:*": false, "DROP TABLE": false,
	} {
		if permRe.MatchString(perm) != ok {
			t.Errorf("permission %q: got %v, want %v", perm, !ok, ok)
		}
	}
}
