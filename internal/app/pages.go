package app

import (
	"html/template"
	"net/http"

	"github.com/Lanturn567/firefly/web"
	"github.com/gin-gonic/gin"
)

func (s *Server) mountPages(r *gin.Engine) {
	r.SetHTMLTemplate(template.Must(template.ParseFS(web.Files, "index.html")))
	page := func(c *gin.Context) { c.HTML(200, "index.html", gin.H{"Title": "Firefly"}) }
	r.GET("/", page)
	r.GET("/app", page)
	r.GET("/app/groups/:g", page)
	r.GET("/assets/:file", func(c *gin.Context) {
		name := c.Param("file")
		if name != "app.js" && name != "style.css" {
			c.Status(404)
			return
		}
		data, err := web.Files.ReadFile(name)
		if err != nil {
			c.Status(404)
			return
		}
		content := "text/javascript; charset=utf-8"
		if name == "style.css" {
			content = "text/css; charset=utf-8"
		}
		c.Data(http.StatusOK, content, data)
	})
}
