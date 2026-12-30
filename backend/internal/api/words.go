package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// Before a request reaches its handler: what the database cannot hold, and names nobody could read in a list.

const longestName = 300

func checkWords(w http.ResponseWriter, r *http.Request) error {
	if strings.ContainsRune(r.URL.Path, 0) || strings.Contains(r.URL.RawQuery, "%00") {
		return bad("invalid_data")
	}
	if r.Body == nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		return bad("invalid_data")
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil // some requests may come without a body: the handler knows
	}
	return walkWords("", v)
}

func walkWords(key string, v any) error {
	switch x := v.(type) {
	case string:
		if strings.ContainsRune(x, 0) {
			return bad("invalid_data")
		}
		if (key == "name" || key == "title" || key == "display_name" || key == "username") && utf8.RuneCountInString(x) > longestName {
			return bad("the_text_is_too_long")
		}
	case []any:
		for _, y := range x {
			if err := walkWords("", y); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, y := range x {
			if err := walkWords(k, y); err != nil {
				return err
			}
		}
	}
	return nil
}

// refused tells whether the database turned a value down: too big a number, letters that do not exist, something that is not there.
func refused(err error) bool {
	var e interface{ SQLState() string }
	return errors.As(err, &e) && (strings.HasPrefix(e.SQLState(), "22") || strings.HasPrefix(e.SQLState(), "23"))
}
