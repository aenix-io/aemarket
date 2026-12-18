package main

import (
	"io"
	"strings"
	"testing"
)

func TestSiblingProductsAndCORSOrigins(t *testing.T) {
	base := map[string]string{"AEMARKET_REPO": "/tmp/sales.git"}
	env := func(extra map[string]string) func(string) string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return envOf(m)
	}
	c, err := parseServe([]string{"--dev-login", "tim"}, env(map[string]string{
		"AEMARKET_PRODUCTS":     `[{"id":"finance","label":"Finance","icon":"finance","url":"https://aefin.workshop.aenix.io","access":"https://aefin.workshop.aenix.io/api/access"}]`,
		"AEMARKET_CORS_ORIGINS": " https://aefin.workshop.aenix.io/ , http://localhost:5173",
	}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Auth.Products) != 1 || c.Auth.Products[0].ID != "finance" || c.Auth.Products[0].Access != "https://aefin.workshop.aenix.io/api/access" {
		t.Fatalf("products: %+v", c.Auth.Products)
	}
	if got := strings.Join(c.Auth.CORSOrigins, ","); got != "https://aefin.workshop.aenix.io,http://localhost:5173" {
		t.Fatalf("origins: %s", got)
	}
	if c, err := parseServe([]string{"--dev-login", "tim"}, env(nil), io.Discard); err != nil || c.Auth.Products != nil || c.Auth.CORSOrigins != nil {
		t.Fatalf("unset: %+v %v", c.Auth, err)
	}
	for _, bad := range []map[string]string{
		{"AEMARKET_PRODUCTS": `{"id":"finance"}`},
		{"AEMARKET_PRODUCTS": `[{"id":"Finance!","label":"F","url":"https://a.test","access":"https://a.test/api/access"}]`},
		{"AEMARKET_PRODUCTS": `[{"id":"f","label":"","url":"https://a.test","access":"https://a.test/api/access"}]`},
		{"AEMARKET_PRODUCTS": `[{"id":"f","label":"F","url":"http://a.test","access":"https://a.test/api/access"}]`},
		{"AEMARKET_PRODUCTS": `[{"id":"f","label":"F","url":"https://a.test","access":"/api/access"}]`},
		{"AEMARKET_PRODUCTS": `[{"id":"f","label":"F","url":"https://a.test","access":"https://a.test/api/access","extra":1}]`},
		{"AEMARKET_PRODUCTS": `[{"id":"f","label":"F","url":"https://a.test","access":"https://a.test/x"},{"id":"f","label":"G","url":"https://b.test","access":"https://b.test/x"}]`},
		{"AEMARKET_CORS_ORIGINS": "https://aefin.test/app"},
		{"AEMARKET_CORS_ORIGINS": "http://aefin.test"},
		{"AEMARKET_CORS_ORIGINS": "*"},
	} {
		if _, err := parseServe([]string{"--dev-login", "tim"}, env(bad), io.Discard); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
