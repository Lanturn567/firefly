package main

import (
 "log"
 "os"
 "github.com/gin-gonic/gin"
)

func main() {
 if os.Getenv("DEV_MODE") != "true" { log.Fatal("V1 requires DEV_MODE=true; no authentication is implemented") }
 r := gin.Default()
 r.GET("/healthz", func(c *gin.Context) { c.JSON(200, gin.H{"status":"ok"}) })
 if err := r.Run("127.0.0.1:8080"); err != nil { log.Fatal(err) }
}
