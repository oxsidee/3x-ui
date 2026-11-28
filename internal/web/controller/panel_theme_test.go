package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

func TestDistPagesCarryThePanelTheme(t *testing.T) {
	gin.SetMode(gin.TestMode)
	page := []byte(`<!doctype html><html><head></head><body></body></html>`)
	oldDistFS := distFS
	SetDistFS(fstest.MapFS{
		"dist/index.html":   {Data: page},
		"dist/login.html":   {Data: page},
		"dist/subpage.html": {Data: page},
	})
	SetPanelThemeProvider(func() string { return `iscreation";alert(1)//` })
	t.Cleanup(func() {
		SetDistFS(oldDistFS)
		SetPanelThemeProvider(nil)
	})
	engine := gin.New()
	engine.Use(sessions.Sessions("3x-ui", cookie.NewStore([]byte("panel-theme-test-secret"))))
	engine.GET("/:page", func(c *gin.Context) { serveDistPage(c, c.Param("page")) })

	for name, themed := range map[string]bool{"index.html": true, "login.html": true, "subpage.html": false} {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+name, nil))
		body := w.Body.String()
		if got := strings.Contains(body, `window.X_UI_THEME="iscreation\";alert(1)//"`); got != themed {
			t.Errorf("%s: escaped theme present = %v, want %v\n%s", name, got, themed, body)
		}
	}
}
