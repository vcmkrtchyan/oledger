package main

import (
	"html/template"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"oledger/internal/db"
	"oledger/internal/format"
	"oledger/internal/handlers"
	"oledger/internal/models"

	"github.com/gin-gonic/gin"
)

// dockerBuild is set at link time for the container image (-X main.dockerBuild=true).
var dockerBuild = "false"

func main() {
	var dbPath string
	if dockerBuild == "true" {
		dbPath = "/app/data/oledger.db"
	} else {
		dbPath = "oledger.db"
	}
	sqlDB, err := db.Open(dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer sqlDB.Close()

	tmpl, err := template.New("").Funcs(template.FuncMap{
		"money":       format.Money,
		"plainAmount": format.PlainAmountForInput,
		"shortTime": func(t time.Time) string {
			if t.IsZero() {
				return "—"
			}
			return t.Local().Format("2006-01-02 15:04")
		},
		"txVerb": func(t models.TxType) string {
			switch t {
			case models.TxDeposit:
				return "Deposited (new capital)"
			case models.TxReturn:
				return "Returned borrow"
			case models.TxBorrow:
				return "Borrowed"
			case models.TxWithdraw:
				return "Withdrew (share)"
			default:
				return string(t)
			}
		},
	}).ParseGlob(filepath.Join("web", "templates", "*.html"))
	if err != nil {
		log.Fatal(err)
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.Static("/static", filepath.Join("web", "static"))

	srv := &handlers.Server{DB: sqlDB}
	r.SetHTMLTemplate(tmpl)
	srv.Register(r)

	const addr = ":8080"
	log.Printf("listening on %s (db %s)", addr, dbPath)
	if err := r.Run(addr); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
