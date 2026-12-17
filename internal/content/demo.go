package content

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Demo stands in for a destination in a local demo (serve
// --dev-fake-connectors): it connects any account, by sign-in or by key,
// and "publishes" without calling anything, answering an example URL.
// The checkpoints run as with a real connector, one per part.
type Demo struct {
	Dest model.Destination
	// Origin is the local server, for the fake consent page.
	Origin string
	seq    atomic.Int64
}

// NewDemo is a demo connector of one destination.
func NewDemo(d model.Destination, origin string) *Demo {
	return &Demo{Dest: d, Origin: strings.TrimRight(origin, "/")}
}

// Destination is the destination it stands in for.
func (d *Demo) Destination() model.Destination { return d.Dest }

// AuthURL sends the owner straight back with a code, as a consent page
// would.
func (d *Demo) AuthURL(_ context.Context, state, redirect, _, instance string) (string, error) {
	return redirect + "?code=demo&state=" + state + "&instance=" + instance, nil
}

// Exchange answers a demo identity; the token expires in 60 days, as
// LinkedIn's do.
func (d *Demo) Exchange(_ context.Context, _, _, _, instance string) (Credentials, Identity, error) {
	n := d.seq.Add(1)
	info, _ := model.Info(d.Dest)
	return Credentials{AccessToken: "demo", ExpiresAt: time.Now().Add(60 * 24 * time.Hour)},
		Identity{RemoteID: "demo-" + strconv.FormatInt(n, 10), Name: info.Label + " (demo)", Handle: "@demo", Instance: instance, MaxCharacters: 500}, nil
}

// Connect accepts any pasted fields.
func (d *Demo) Connect(_ context.Context, values map[string]string) (Credentials, Identity, error) {
	info, _ := model.Info(d.Dest)
	name := values["handle"]
	if name == "" {
		name = values["chat_id"]
	}
	if name == "" {
		name = info.Label + " (demo)"
	}
	return Credentials{Values: map[string]string{"demo": "1"}}, Identity{RemoteID: "demo-" + name, Name: name}, nil
}

// Publish records a step per part and answers an example URL.
func (d *Demo) Publish(_ context.Context, r Request) (Published, error) {
	for i := range r.Variant.Parts {
		step := fmt.Sprintf("part:%d", i+1)
		if _, ok := r.Done(step); ok {
			continue
		}
		if err := r.Save(step, "demo-"+r.Variant.ID+"-"+strconv.Itoa(i+1)); err != nil {
			return Published{}, err
		}
	}
	id := "demo-" + r.Variant.ID
	return Published{RemoteID: id, URL: d.Origin + "/content/posts/" + r.Variant.ID + "?demo=" + string(d.Dest)}, nil
}
