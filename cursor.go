package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/0xironclad/scribe/internal/store"
)

func encodeCursor(c store.Cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (store.Cursor, error) {
	var c store.Cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if c.ID <= 0 || c.UpdatedAt.IsZero() {
		return c, errors.New("incomplete cursor")
	}
	return c, nil
}
