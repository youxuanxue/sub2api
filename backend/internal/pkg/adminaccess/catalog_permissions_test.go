package adminaccess

import "testing"

func TestScopedPermissionCatalogRequiresExplicitGrant(t *testing.T) {
	for _, id := range []string{"accounts.identity.read", "accounts.usage.read", "accounts.options.write", "accounts.rate.write", "groups.list.read", "groups.capacity.read", "openai.tokens.refresh"} {
		found := false
		for _, entry := range PermissionCatalog() {
			if entry.ID == id {
				found = true
			}
		}
		if !found {
			t.Errorf("权限未登记: %s", id)
		}
	}
	if RouteAllowed(Policy{}, "POST", "/api/v1/admin/openai/refresh-token") {
		t.Fatal("旧策略不得继承新增权限")
	}
	if RouteAllowed(Policy{GlobalPermissions: []string{"users.read"}}, "POST", "/api/v1/admin/users/platform-quotas/batch") {
		t.Fatal("users.read 不得隐式获得批量用户平台额度读取权限")
	}
	if !RouteAllowed(Policy{GlobalPermissions: []string{"users.quotas.read"}}, "POST", "/api/v1/admin/users/platform-quotas/batch") {
		t.Fatal("users.quotas.read 应允许调用 POST /api/v1/admin/users/platform-quotas/batch")
	}
}
