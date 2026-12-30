// Demo of visit-api: go run ./example, then open http://127.0.0.1:8106
package main

import (
	"database/sql"
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"time"

	themeui "github.com/SORNISITH/theme-ui"
	visitapi "github.com/SORNISITH/visit-api"
	"github.com/gin-gonic/gin"
	_ "modernc.org/sqlite"
)

//go:embed index.html
var pageText string

var page = template.Must(template.New("page").Parse(pageText))

// check [Private]: stops the demo on a setup error.
func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	db, err := sql.Open("sqlite", ":memory:")
	check(err)
	db.SetMaxOpenConns(1)
	r := gin.New()
	check(themeui.New(themeui.Config{Router: r, Pick: func(c *gin.Context) themeui.Theme {
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		return theme
	}}).Init())
	visits := visitapi.New(visitapi.Config{
		Router: r, DB: db, Dialect: "sqlite", Key: []byte("demo-secret-key-0123456789abcdef"), Admin: func(*gin.Context) {},
	})
	check(visits.Init())
	// Seed a few past days so the report is not empty.
	now := time.Now()
	for back := 6; back >= 0; back-- {
		day := now.AddDate(0, 0, -back).Format(time.DateOnly)
		for i, views := range []int{2 + back, 1 + back} {
			_, err := db.Exec("INSERT OR REPLACE INTO nz_visits (id, day, views) VALUES (?, ?, ?)", day+":seed-"+string(rune('a'+i)), day, views)
			check(err)
		}
	}
	r.GET("/", func(c *gin.Context) {
		if name, set := c.GetQuery("theme"); set {
			if theme, ok := themeui.Find(name); ok {
				c.SetCookie("theme", theme.Name, 0, "/", "", false, true)
			} else {
				c.SetCookie("theme", "", -1, "/", "", false, true)
			}
			c.Redirect(http.StatusSeeOther, "/")
			return
		}
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		c.Header("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(c.Writer, gin.H{"Themes": themeui.Themes, "Theme": theme}); err != nil {
			log.Print(err)
		}
	})
	r.GET("/about", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>About</title><style>body{margin:0;padding:1rem;font:16px/1.5 var(--nz-font,system-ui,sans-serif);background:var(--nz-bg,#f2f2f2);color:var(--nz-text,#222)}a{color:var(--nz-primary,#1f5fa8)}</style></head><body><h1>About page</h1><p>Opening this HTML page counts one more view.</p><p><a href="/">Back to the report</a></p></body></html>`))
	})
	check(r.Run("127.0.0.1:8106"))
}
