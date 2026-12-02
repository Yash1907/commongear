package main

import (
	"context"
	"github.com/Yash1907/commongear/internal/app"
	"log"
	"os"
)

func main() {
	ctx := context.Background()
	db, e := app.Open(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	if e = app.Migrate(ctx, db); e != nil {
		log.Fatal(e)
	}
	log.Print("Migrations applied")
}
