package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"ragflow/internal/entity"
	"ragflow/internal/permission"
	"ragflow/internal/service"
)

func TestManagementAccessRequiresExplicitAuditedSession(t *testing.T) {
	db := setupListDatasetsTestDB(t)
	if err := db.AutoMigrate(&entity.ManagementAccess{}, &entity.PlatformEvent{}); err != nil {
		t.Fatal(err)
	}
	valid := "1"
	if err := db.Create(&entity.Tenant{ID: "org", WorkspaceType: entity.WorkspaceEnterprise, Status: &valid}).Error; err != nil {
		t.Fatal(err)
	}
	admin := false
	user := &entity.User{ID: "operator", IsSuperuser: &admin}
	action := func(name, body string, cookie *http.Cookie) *http.Response {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/platform/"+name, strings.NewReader(body))
		c.Set("user", user)
		if cookie != nil {
			c.Request.AddCookie(cookie)
		}
		c.Params = gin.Params{{Key: "action", Value: name}}
		PlatformAction(c)
		return w.Result()
	}
	body := "{\"tenant\":\"org\",\"reason\":\"support\"}"
	check := func(n int64) {
		var count int64
		if err := db.Model(&entity.PlatformEvent{}).Count(&count).Error; err != nil || count != n {
			t.Fatalf("audit count %d want %d: %v", count, n, err)
		}
	}
	if len(action("enter", body, nil).Cookies()) != 0 {
		t.Fatal("non-admin entered")
	}
	admin = true
	if len(action("enter", `{"tenant":"org"}`, nil).Cookies()) != 0 {
		t.Fatal("missing reason accepted")
	}
	check(0)
	cookies := action("enter", body, nil).Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatal("expected HttpOnly management cookie")
	}
	check(1)
	verify := func(want bool) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/api/v1/datasets", nil)
		c.Request.AddCookie(cookies[0])
		identity := &service.AuthIdentity{User: user}
		if resolveManagement(c, identity) != want || permission.HasManagementAccess(c.Request.Context(), user.ID, "org") != want || permission.HasManagementAccess(c.Request.Context(), user.ID, "other") {
			t.Fatal("incorrect management scope")
		}
	}
	verify(true)
	check(2)
	action("exit", "{}", cookies[0])
	verify(false)
	check(3)
}
