// Package visitapi:
//
//	visits := visitapi.New(visitapi.Config{Router: r, DB: db.DB, Dialect: string(db.Dialect), Key: sessionKey, Admin: perms.Require("reports", "manage")})
//	err := visits.Init() // before the pages that count
//	days, err := visits.Days(ctx, 30)
//
// Routes: GET /api/visits?days=30
// Custom: Config{Skip: []string{"/admin"}, Zone: phnomPenh}
package visitapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	dbtable "github.com/SORNISITH/db-table"
	"github.com/gin-gonic/gin"
)

// Day [Public]: the visitors of one day.
type Day struct {
	Day      string `json:"day"`      // "2026-12-26"
	Visitors int64  `json:"visitors"` // one device counts once a day
	Views    int64  `json:"views"`    // opened pages
}

// visitor [Private]: one device on one day; the internet address is not saved, only a hash that is new every day.
type visitor struct {
	ID    string `db:"id,key,size=40"` // "2026-12-26:hash"
	Day   string `db:"day,size=10,index"`
	Views int64  `db:"views"`
}

// Config [Public]: settings and dependencies.
type Config struct {
	Router  gin.IRouter     // required, counts all routes that are added after Init
	DB      *sql.DB         // required
	Dialect string          // "sqlite" (default) | "postgres" | "mysql"
	Key     []byte          // required, a secret of 32 bytes for the hash
	Table   string          // "nz_visits" (default)
	Prefix  string          // "/api/visits" (default)
	Skip    []string        // []string{"/admin"}, pages that do not count
	Zone    *time.Location  // time.Local (default), when a day starts
	Admin   gin.HandlerFunc // perms.Require("reports", "manage"); nil -> no route
	Logger  *slog.Logger    // slog.Default() (default)
}

// Module [Public]: counts visitors without cookies.
type Module struct {
	config Config
	table  dbtable.Table[visitor]
}

var robots = regexp.MustCompile(`(?i)bot|crawl|spider|slurp|preview|curl|wget|python|headless|monitor|^$`)

// New [Public]: creates the module.
func New(config Config) *Module {
	for value, fallback := range map[*string]string{&config.Dialect: "sqlite", &config.Table: "nz_visits", &config.Prefix: "/api/visits"} {
		if *value == "" {
			*value = fallback
		}
	}
	if config.Zone == nil {
		config.Zone = time.Local
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Module{config, dbtable.Table[visitor]{DB: config.DB, Dialect: config.Dialect, Name: config.Table}}
}

// Init [Public]: creates the table, starts to count and mounts the route.
func (m *Module) Init() error {
	c := m.config
	if c.Router == nil || c.DB == nil || len(c.Key) < 16 {
		return errors.New("visit-api: Router, DB and Key are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := m.table.Sync(ctx); err != nil {
		return fmt.Errorf("visit-api: %w", err)
	}
	c.Router.Use(m.count)
	if c.Admin != nil {
		c.Router.GET(c.Prefix, c.Admin, m.handleDays)
	}
	return nil
}

// count [Private]: counts a page after it is made; an error never stops the page.
func (m *Module) count(c *gin.Context) {
	c.Next()
	if c.GetHeader("X-Preload") != "" || strings.HasPrefix(c.GetHeader("Sec-Purpose"), "prefetch") { // loaded early, nobody looks at it yet
		return
	}
	if c.Request.Method != http.MethodGet || c.Writer.Status() != http.StatusOK || !strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/html") || robots.MatchString(c.Request.UserAgent()) {
		return
	}
	for _, skip := range m.config.Skip {
		if strings.HasPrefix(c.Request.URL.Path, skip) {
			return
		}
	}
	day := time.Now().In(m.config.Zone).Format(time.DateOnly)
	sum := hmac.New(sha256.New, m.config.Key)
	fmt.Fprint(sum, day, "|", c.ClientIP(), "|", c.Request.UserAgent())
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	defer cancel()
	if err := m.add(ctx, visitor{ID: day + ":" + hex.EncodeToString(sum.Sum(nil)[:12]), Day: day, Views: 1}); err != nil {
		m.config.Logger.Warn("visit-api: count", "error", err)
	}
}

// add [Private]: counts one page of a visitor.
func (m *Module) add(ctx context.Context, v visitor) error {
	for range 2 { // the second time: another request made the row
		if n, err := m.table.Exec(ctx, "UPDATE {t} SET views = views + 1 WHERE id = ?", v.ID); err != nil || n > 0 {
			return err
		}
		if m.table.Insert(ctx, v) == nil {
			return nil
		}
	}
	return errors.New("the visitor is not saved")
}

// Days [Public]: returns the last days, today included, oldest first; 30 (default), 366 at most.
func (m *Module) Days(ctx context.Context, days int) ([]Day, error) {
	if days <= 0 {
		days = 30
	}
	days = min(days, 366)
	now := time.Now().In(m.config.Zone)
	out, place := make([]Day, days), map[string]int{}
	for i := range out {
		out[i].Day = now.AddDate(0, 0, i-days+1).Format(time.DateOnly)
		place[out[i].Day] = i
	}
	mark := "?"
	if m.config.Dialect == "postgres" {
		mark = "$1"
	}
	rows, err := m.config.DB.QueryContext(ctx, "SELECT day, COUNT(*), SUM(views) FROM "+m.config.Table+" WHERE day >= "+mark+" GROUP BY day", out[0].Day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d Day
		if err := rows.Scan(&d.Day, &d.Visitors, &d.Views); err != nil {
			return nil, err
		}
		if i, ok := place[d.Day]; ok {
			out[i] = d
		}
	}
	return out, rows.Err()
}

// Clean [Public]: deletes days that are older; visits.Clean(ctx, 366*24*time.Hour).
func (m *Module) Clean(ctx context.Context, older time.Duration) error {
	_, err := m.table.Exec(ctx, "DELETE FROM {t} WHERE day < ?", time.Now().Add(-older).In(m.config.Zone).Format(time.DateOnly))
	return err
}

// handleDays [Route]: GET /api/visits?days=30
func (m *Module) handleDays(c *gin.Context) {
	days, _ := strconv.Atoi(c.Query("days"))
	list, err := m.Days(c.Request.Context(), days)
	if err != nil {
		m.config.Logger.Error("visit-api: days", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "something went wrong, try again"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, list)
}
