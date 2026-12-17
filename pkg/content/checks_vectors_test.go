package content

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The vectors shared with web/src/content/checks.test.ts: the composer and
// the backend count and check the same.

type vecText struct {
	Text   string `json:"text"`
	Repeat string `json:"repeat"`
	Times  int    `json:"times"`
	Suffix string `json:"suffix"`
}

func (t vecText) String() string {
	if t.Repeat != "" {
		return strings.Repeat(t.Repeat, t.Times) + t.Suffix
	}
	return t.Text
}

type vectors struct {
	Counters []struct {
		vecText
		X               *int     `json:"x"`
		Mastodon        *int     `json:"mastodon"`
		Graphemes       *int     `json:"graphemes"`
		Characters      *int     `json:"characters"`
		Bytes           *int     `json:"bytes"`
		URLs            []string `json:"urls"`
		LinkedInEscaped *string  `json:"linkedin_escaped"`
		SeeMore         *struct {
			Shown string `json:"shown"`
			Cut   bool   `json:"cut"`
		} `json:"see_more"`
		SeeMoreLen int      `json:"see_more_len"`
		SeeMoreCut bool     `json:"see_more_cut"`
		Facets     []Facet  `json:"facets"`
		Split      []string `json:"split"`
	} `json:"counters"`
	Variants []struct {
		Name         string            `json:"name"`
		Destination  Destination       `json:"destination"`
		Parts        []vecText         `json:"parts"`
		Fields       map[string]string `json:"fields"`
		FirstComment string            `json:"first_comment"`
		Account      *struct {
			Premium       bool `json:"premium"`
			MaxCharacters int  `json:"max_characters"`
		} `json:"account"`
		Codes []string `json:"codes"`
		XCost *float64 `json:"x_cost"`
	} `json:"variants"`
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/check_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCounterVectors(t *testing.T) {
	for _, c := range loadVectors(t).Counters {
		s := c.String()
		name := s
		if len(name) > 30 {
			name = name[:30]
		}
		t.Run(name, func(t *testing.T) {
			eq := func(what string, got int, want *int) {
				if want != nil && got != *want {
					t.Errorf("%s = %d, want %d", what, got, *want)
				}
			}
			eq("XLength", XLength(s), c.X)
			eq("MastodonLength", MastodonLength(s), c.Mastodon)
			eq("Graphemes", Graphemes(s), c.Graphemes)
			eq("Characters", Characters(s), c.Characters)
			eq("bytes", len(s), c.Bytes)
			if c.URLs != nil && !reflect.DeepEqual(URLs(s), c.URLs) {
				t.Errorf("URLs = %q, want %q", URLs(s), c.URLs)
			}
			if c.LinkedInEscaped != nil && EscapeLinkedIn(s) != *c.LinkedInEscaped {
				t.Errorf("EscapeLinkedIn = %q, want %q", EscapeLinkedIn(s), *c.LinkedInEscaped)
			}
			shown, cut := SeeMore(s)
			if c.SeeMore != nil && (shown != c.SeeMore.Shown || cut != c.SeeMore.Cut) {
				t.Errorf("SeeMore = %q %v, want %q %v", shown, cut, c.SeeMore.Shown, c.SeeMore.Cut)
			}
			if c.SeeMoreLen > 0 && (Characters(shown) != c.SeeMoreLen || cut != c.SeeMoreCut) {
				t.Errorf("SeeMore = %d %v, want %d %v", Characters(shown), cut, c.SeeMoreLen, c.SeeMoreCut)
			}
			if c.Split != nil && !reflect.DeepEqual(SplitParagraphs(s), c.Split) {
				t.Errorf("SplitParagraphs = %q, want %q", SplitParagraphs(s), c.Split)
			}
			if c.Facets != nil && !reflect.DeepEqual(BlueskyFacets(s), c.Facets) {
				t.Errorf("BlueskyFacets = %+v, want %+v", BlueskyFacets(s), c.Facets)
			}
		})
	}
}

func TestVariantVectors(t *testing.T) {
	for _, c := range loadVectors(t).Variants {
		t.Run(c.Name, func(t *testing.T) {
			v := Variant{Destination: c.Destination, Fields: c.Fields, FirstComment: c.FirstComment}
			for _, p := range c.Parts {
				v.Parts = append(v.Parts, Part{Text: p.String()})
			}
			var acct *Account
			if c.Account != nil {
				acct = &Account{Destination: c.Destination, Premium: c.Account.Premium, MaxCharacters: c.Account.MaxCharacters}
			}
			got := codes(LengthChecks(v, acct))
			want := append([]string{}, c.Codes...)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("codes = %v, want %v", got, want)
			}
			if c.XCost != nil && math.Abs(XCost(v)-*c.XCost) > 1e-9 {
				t.Errorf("XCost = %v, want %v", XCost(v), *c.XCost)
			}
		})
	}
}

func codes(cs []Check) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Code)
	}
	sort.Strings(out)
	return out
}
