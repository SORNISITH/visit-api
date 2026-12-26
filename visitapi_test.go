package visitapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	dbconnector "github.com/SORNISITH/db-connector"
	"github.com/gin-gonic/gin"
)

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func TestVisits(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, dsn := range map[string]string{
		"sqlite":   filepath.Join(t.TempDir(), "test.db"),
		"postgres": env("DB_TEST_POSTGRES_DSN", "postgres://nzshare:nzshare@127.0.0.1:5432/nzshare?sslmode=disable"),
		"mysql":    env("DB_TEST_MYSQL_DSN", "nzshare:nzshare@tcp(127.0.0.1:3306)/nzshare?parseTime=true"),
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			db, err := dbconnector.Open(ctx, dbconnector.Config{Dialect: dbconnector.Dialect(name), DSN: dsn})
			if err != nil {
				if name == "sqlite" {
					t.Fatal(err)
				}
				t.Skip("no server: ", err)
			}
			defer db.Close()
			table := fmt.Sprintf("nz_test_%d", time.Now().UnixNano()%1e10)
			defer db.DB.Exec("DROP TABLE IF EXISTS " + table)
			r := gin.New()
			m := New(Config{Router: r, DB: db.DB, Dialect: name, Table: table, Key: make([]byte, 32), Skip: []string{"/admin"}, Admin: func(*gin.Context) {}})
			if err := m.Init(); err != nil {
				t.Fatal(err)
			}
			page := func(c *gin.Context) { c.Data(200, "text/html; charset=utf-8", []byte("hi")) }
			r.GET("/", page)
			r.GET("/admin/x", page)
			r.GET("/data", func(c *gin.Context) { c.JSON(200, 1) })
			visit := func(agent, path string) *httptest.ResponseRecorder {
				q := httptest.NewRequest(http.MethodGet, path, nil)
				q.Header.Set("User-Agent", agent)
				w := httptest.NewRecorder()
				r.ServeHTTP(w, q)
				return w
			}
			for _, v := range [][2]string{{"Firefox", "/"}, {"Firefox", "/"}, {"Chrome", "/"}, {"Googlebot", "/"}, {"", "/"}, {"Firefox", "/data"}, {"Firefox", "/admin/x"}, {"Firefox", "/none"}} {
				visit(v[0], v[1])
			}
			var days []Day
			if err := json.Unmarshal(visit("Firefox", "/api/visits?days=7").Body.Bytes(), &days); err != nil || len(days) != 7 || days[6].Visitors != 2 || days[6].Views != 3 || days[5].Views != 0 {
				t.Fatal(days, err)
			}
			if err := m.Clean(ctx, -48*time.Hour); err != nil {
				t.Fatal(err)
			}
			if days, err = m.Days(ctx, 0); err != nil || len(days) != 30 || days[29].Views != 0 {
				t.Error(days, err)
			}
		})
	}
	if New(Config{}).Init() == nil {
		t.Error("no settings accepted")
	}
}
