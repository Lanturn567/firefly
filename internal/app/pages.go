package app
import "github.com/gin-gonic/gin"
func(s *Server)mountPages(r *gin.Engine){r.GET("/",func(c *gin.Context){c.Data(200,"text/html; charset=utf-8",[]byte("<h1>Firefly</h1><p>Shared expenses, clearly.</p><p>V1 interface in progress.</p>"))})}
