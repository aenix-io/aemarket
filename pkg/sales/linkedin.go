package sales

import (
	"net/url"
	"strings"
)

// LinkedInPost parses the address of a LinkedIn post: ok for
// linkedin.com/posts/<handle>_... (handle set, lower case) and
// linkedin.com/feed/update/... (no handle: the address does not say whose
// post it is).
func LinkedInPost(raw string) (handle string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !linkedInHost(u.Host) {
		return "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) >= 2 && parts[0] == "posts":
		h, _, _ := strings.Cut(parts[1], "_")
		if h, err = url.PathUnescape(h); err != nil {
			return "", false
		}
		return strings.ToLower(h), h != ""
	case len(parts) >= 3 && parts[0] == "feed" && parts[1] == "update":
		return "", true
	}
	return "", false
}

// LinkedInHandle is the handle of a person's LinkedIn profile
// (linkedin.com/in/<handle>), lower case; "" for anything else.
func LinkedInHandle(profile string) string {
	s := strings.TrimSpace(profile)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || !linkedInHost(u.Host) {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "in" {
		return ""
	}
	h, err := url.PathUnescape(parts[1])
	if err != nil {
		return ""
	}
	return strings.ToLower(h)
}

func linkedInHost(h string) bool {
	h = strings.ToLower(h)
	return h == "linkedin.com" || strings.HasSuffix(h, ".linkedin.com")
}

// PostOwner finds the person whose LinkedIn handle a post's address names:
// among the people of companyID first, then anyone; -1 when none. Excluded
// people are not matched.
func PostOwner(people []Person, postURL, companyID string) int {
	h, ok := LinkedInPost(postURL)
	if !ok || h == "" {
		return -1
	}
	found := -1
	for i, p := range people {
		if p.Excluded != nil || LinkedInHandle(p.LinkedIn) != h {
			continue
		}
		if companyID != "" && p.CompanyID == companyID {
			return i
		}
		if found < 0 {
			found = i
		}
	}
	return found
}
