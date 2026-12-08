package sales

import "testing"

func TestLinkedInPostAddresses(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.linkedin.com/posts/bobbykgeorge_sovereign-cloud-activity-7270-abcd": "bobbykgeorge",
		"https://linkedin.com/posts/Anna-Berg-1a2b_x":                                    "anna-berg-1a2b",
		"https://www.linkedin.com/feed/update/urn:li:activity:7270/":                     "",
	} {
		if h, ok := LinkedInPost(raw); !ok || h != want {
			t.Fatalf("LinkedInPost(%q) = %q, %v", raw, h, ok)
		}
	}
	for _, raw := range []string{"https://www.linkedin.com/in/anna", "https://example.com/posts/anna_x", "https://www.linkedin.com/company/3m/posts/"} {
		if _, ok := LinkedInPost(raw); ok {
			t.Fatalf("%q is not a post", raw)
		}
	}
	if LinkedInHandle("linkedin.com/in/BobbyKGeorge/") != "bobbykgeorge" || LinkedInHandle("https://www.linkedin.com/company/3m") != "" {
		t.Fatal("profile handles")
	}
	people := []Person{
		{ID: "x", Name: "Bobby elsewhere", CompanyID: "other", LinkedIn: "https://www.linkedin.com/in/bobbykgeorge"},
		{ID: "y", Name: "Bobby George", CompanyID: "3m", LinkedIn: "linkedin.com/in/bobbykgeorge"},
	}
	post := "https://www.linkedin.com/posts/bobbykgeorge_x-activity-1"
	if PostOwner(people, post, "3m") != 1 || PostOwner(people, post, "") != 0 || PostOwner(people, "https://www.linkedin.com/posts/3m_x", "3m") != -1 {
		t.Fatal("the company's person first, then anyone, and a company page is nobody")
	}
}
