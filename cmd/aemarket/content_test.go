package main

import (
	"testing"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

func TestContentRegistry(t *testing.T) {
	env := map[string]string{"AEMARKET_X_CLIENT_ID": "x", "AEMARKET_BROWSER_TOKEN": " t "}
	c := parseContent(func(k string) string { return env[k] }, "/data")
	if c.SecretsFile != "/data/content-secrets.json" || c.BrowserToken != "t" {
		t.Fatalf("config %+v", c)
	}
	reg := contentRegistry(c, false, "https://am.example")
	if _, ok := reg.OAuth[pub.DestX]; !ok {
		t.Fatal("X signs in when its client is set")
	}
	if _, ok := reg.OAuth[pub.DestLinkedInPage]; ok {
		t.Fatal("LinkedIn without a client is not offered")
	}
	for _, d := range []pub.Destination{pub.DestTelegram, pub.DestBluesky, pub.DestDevTo, pub.DestHashnode, pub.DestAenixBlog, pub.DestCozystackBlog} {
		if _, ok := reg.Tokens[d]; !ok {
			t.Fatalf("%s connects with a pasted key", d)
		}
	}
	if _, ok := reg.Publishers[pub.DestHN]; !ok {
		t.Fatal("the handoff destinations publish")
	}
	demo := contentRegistry(c, true, "http://127.0.0.1:8806")
	if _, ok := demo.OAuth[pub.DestLinkedInPage]; !ok {
		t.Fatal("the demo connects everything")
	}
	if _, ok := demo.Publishers[pub.DestK8sBlog]; ok {
		t.Fatal("the Kubernetes blog is never faked")
	}
}
