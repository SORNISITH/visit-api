# visit-api: How many people visit your site

**[Example](https://sornisith.github.io/example/visit-api)**

Counts visitors and opened pages for each day. No cookies and no saved internet addresses: a visitor is a hash that is new every day. Robots do not count.

## Configuration

```go
visits := visitapi.New(visitapi.Config{
	Router: r, DB: db.DB, Dialect: string(db.Dialect), Key: key, // 32 random bytes, always the same
	Skip: []string{"/admin"}, Admin: perms.Require("reports", "manage"),
})
err := visits.Init() // before the pages that count
jobs.Every("clean visits", 24*time.Hour, func(ctx context.Context) error { return visits.Clean(ctx, 366*24*time.Hour) })
```

### Config

| Field | Type | Default |
| --- | --- | --- |
| `Router` | `gin.IRouter` | required; counts routes that are added after `Init` |
| `DB` | `*sql.DB` | required |
| `Key` | `[]byte` | required, 16 bytes or more |
| `Dialect` | `string` | `"sqlite"`, `"postgres"`, `"mysql"` |
| `Table` | `string` | `"nz_visits"` |
| `Prefix` | `string` | `"/api/visits"` |
| `Skip` | `[]string` | none; starts of paths that do not count |
| `Zone` | `*time.Location` | `time.Local` |
| `Admin` | `gin.HandlerFunc` | none = no route |
| `Logger` | `*slog.Logger` | `slog.Default()` |

## Custom

```go
days, err := visits.Days(ctx, 7) // your own page
fmt.Println(days[6].Visitors, "people today")
```

## API

- `visitapi.New(config Config) *Module`, `(m *Module) Init() error`
- `Days(ctx, days int) ([]Day, error)`: `Day`, `Visitors`, `Views`; oldest first, 366 at most
- `Clean(ctx, older time.Duration) error`

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | `/api/visits?days=30` | `[{"day": "2026-12-26", "visitors": 12, "views": 40}]` |

## Limits

- Only HTML pages with status 200 count.
- Many people behind one address with the same browser count as one.
- Each opened page is one write in the database.
