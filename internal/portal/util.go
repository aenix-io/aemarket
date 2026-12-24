package portal

import (
	"crypto/rand"
	"encoding/base32"
	"reflect"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/mail"
)

// newID is a random name of 80 bits. It stands in the addresses guests see,
// so it carries neither a time nor an order.
func newID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b) // never fails: crypto/rand stops the program instead
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}

// changed names the fields that differ between two records, as the files
// call them.
func changed[T any](a, b T) []string {
	var out []string
	x, y := reflect.ValueOf(a), reflect.ValueOf(b)
	for i := range x.NumField() {
		name, _, _ := strings.Cut(x.Type().Field(i).Tag.Get("yaml"), ",")
		if name != "-" && !x.Field(i).Equal(y.Field(i)) {
			out = append(out, name)
		}
	}
	return out
}

// compareStrings compares pairs of strings until one differs.
func compareStrings(pairs ...string) int {
	for i := 0; i+1 < len(pairs); i += 2 {
		if c := strings.Compare(pairs[i], pairs[i+1]); c != 0 {
			return c
		}
	}
	return 0
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// sameAddress compares two addresses as the sign-in does.
func sameAddress(a, b string) bool {
	x, _ := mail.Normalize(a)
	y, _ := mail.Normalize(b)
	return x == y
}
