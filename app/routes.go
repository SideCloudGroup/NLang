package app

import (
	"context"
	"net/http"
	"time"

	"github.com/SideCloudGroup/NLang/app/api"
	"github.com/SideCloudGroup/NLang/app/common"
	"github.com/SideCloudGroup/NLang/app/service"
	"github.com/SideCloudGroup/NLang/frontend"
	"github.com/SideCloudGroup/NLang/internal/mcp"
	"github.com/gin-gonic/gin"
	"github.com/micoya/gocraft/cdao"
	"github.com/micoya/gocraft/chttp"
)

func RegisterRoutes(server *chttp.Server, dao *cdao.DAO, dictionary *api.DictionaryHandler, auth *api.AuthHandler, svc *service.DictionaryService) error {
	router := server.Engine()
	router.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := dao.HealthCheck(ctx); err != nil {
			c.String(503, "database unavailable")
			return
		}
		c.String(200, "ok")
	})

	origin := http.NewCrossOriginProtection()
	v1 := router.Group("/api/v1", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if err := origin.Check(c.Request); err != nil {
			common.Fail(c, 403, 10002, "请求来源无效")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		c.Next()
	})
	v1.POST("/auth/login", auth.Login)
	v1.POST("/auth/token", auth.Token)
	v1.GET("/dictionary/lookup", dictionary.Lookup)
	v1.POST("/dictionary/segment", dictionary.Segment)

	admin := v1.Group("", auth.Require)
	admin.GET("/admins", auth.ListAdmins)
	admin.POST("/admins/create", auth.CreateAdmin)
	admin.POST("/admins/delete", auth.DeleteAdmin)
	admin.GET("/auth/session", auth.Session)
	admin.POST("/auth/logout", auth.Logout)
	admin.POST("/auth/change_password", auth.ChangePassword)
	admin.GET("/dictionary/list", dictionary.List)
	admin.POST("/dictionary/create", dictionary.Create)
	admin.POST("/dictionary/update", dictionary.Update)
	admin.POST("/dictionary/delete", dictionary.Delete)

	router.Any("/mcp", gin.WrapH(mcp.NewHandler(svc, auth.AuthorizeBearer)))

	files, err := frontend.Files()
	if err != nil {
		return err
	}
	static := gin.WrapH(http.FileServerFS(files))
	for _, path := range []string{"/", "/admin/", "/assets/*file"} {
		router.GET(path, static)
		router.HEAD(path, static)
	}
	return nil
}
