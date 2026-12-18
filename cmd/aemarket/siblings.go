package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/aenix-io/aemarket/internal/api"
)

// productID is the form of a sibling product's id.
var productID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// parseProducts reads AEMARKET_PRODUCTS: a JSON list of the sibling
// products the sidebar may link to, e.g.
// [{"id":"finance","label":"Finance","icon":"finance","url":"https://aefin.example","access":"https://aefin.example/api/access"}].
func parseProducts(raw string) ([]api.Product, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var products []api.Product
	if err := dec.Decode(&products); err != nil {
		return nil, fmt.Errorf("AEMARKET_PRODUCTS: not a JSON list of products: %w", err)
	}
	seen := map[string]bool{}
	for i, p := range products {
		p.ID, p.Label, p.Icon = strings.TrimSpace(p.ID), strings.TrimSpace(p.Label), strings.TrimSpace(p.Icon)
		p.URL, p.Access = strings.TrimSpace(p.URL), strings.TrimSpace(p.Access)
		switch {
		case !productID.MatchString(p.ID):
			return nil, fmt.Errorf("AEMARKET_PRODUCTS: product %d: id %q must be lowercase letters, digits and dashes", i+1, p.ID)
		case seen[p.ID]:
			return nil, fmt.Errorf("AEMARKET_PRODUCTS: product id %q is listed twice", p.ID)
		case p.Label == "":
			return nil, fmt.Errorf("AEMARKET_PRODUCTS: product %q has no label", p.ID)
		}
		if err := absoluteURL(p.URL); err != nil {
			return nil, fmt.Errorf("AEMARKET_PRODUCTS: product %q: url: %w", p.ID, err)
		}
		if err := absoluteURL(p.Access); err != nil {
			return nil, fmt.Errorf("AEMARKET_PRODUCTS: product %q: access: %w", p.ID, err)
		}
		seen[p.ID] = true
		products[i] = p
	}
	return products, nil
}

// absoluteURL accepts an HTTPS address, or HTTP on a loopback host for a
// local run.
func absoluteURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("%q is not an absolute address", raw)
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !loopbackHost(u.Hostname())) {
		return fmt.Errorf("%q must be https", raw)
	}
	return nil
}

func loopbackHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// parseCORSOrigins reads AEMARKET_CORS_ORIGINS: the comma-separated origins
// of the sibling products whose browser UI may read the visitor's access
// and the CRM's companies and deals.
func parseCORSOrigins(raw string) ([]string, error) {
	var out []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); o == "" {
			continue
		}
		u, err := url.Parse(o)
		if err != nil || absoluteURL(o) != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("AEMARKET_CORS_ORIGINS: %q is not an HTTPS origin such as https://aefin.example.com", o)
		}
		out = append(out, u.Scheme+"://"+u.Host)
	}
	return out, nil
}
