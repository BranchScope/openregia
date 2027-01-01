package api

import (
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	"openregia/internal/model"
)

// Every word is looked for in the whole library: with two hundred of them, one request kept the database busy for twenty seconds.
func TestSearchWords(t *testing.T) {
	schema.RegisterSerializer("secret", schema.JSONSerializer{})
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=x dbname=x sslmode=disable"), &gorm.Config{DisableAutomaticPing: true, DryRun: true, Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]int{"": 0, "one two": 2, strings.Repeat("a ", 200): 10} {
		if n := strings.Count(searchMedia(db.Model(&model.Media{}), text).Find(&[]model.Media{}).Statement.SQL.String(), "ILIKE"); n != want {
			t.Errorf("%.20q: %d words", text, n)
		}
	}
}
