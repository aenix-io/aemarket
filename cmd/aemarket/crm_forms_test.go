package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const goodForm = `slug: contact
title: Contact us
fields:
- key: email
  label: Email
  type: email
  required: true
  maps_to: person.email
target:
  kind: lead
active: true
`

const badForm = `slug: demo
title: Demo
fields:
- key: email
  label: Email
  type: email
  maps_to: person.email
target:
  kind: deal
  pipeline_id: pd-5
  stage_id: pd-27
`

func TestLoadForms(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"contact.yaml": goodForm, "demo.yaml": badForm, "notes.txt": "ignored"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fs, names, err := readForms(dir)
	if err != nil || len(fs) != 2 || names[0] != "contact.yaml" || fs[1].Slug != "demo" {
		t.Fatalf("%v %v %v", fs, names, err)
	}
	f := salestest.New(t)
	var out bytes.Buffer
	stdout = &out
	defer func() { stdout = os.Stdout }()
	err = loadFormsInto(context.Background(), f.Store, "tim", fs, names, false)
	if !errors.Is(err, ErrInvalidForms) {
		t.Fatalf("an invalid form fails the command: %v", err)
	}
	report := out.String()
	if !strings.Contains(report, "created    contact") || !strings.Contains(report, "invalid    demo") || !strings.Contains(report, `The pipeline "pd-5" does not exist`) {
		t.Fatalf("report:\n%s", report)
	}
	if got := f.Store.Data().CRM.Forms; len(got) != 1 || got[0].Slug != "contact" {
		t.Fatalf("the valid one is written: %+v", got)
	}
	out.Reset()
	if err := loadFormsInto(context.Background(), f.Store, "tim", fs[:1], names[:1], false); err != nil || !strings.Contains(out.String(), "unchanged") {
		t.Fatalf("again: %v\n%s", err, out.String())
	}

	// A choice the CRM field lacks is a warning, and the form is written.
	opts := []model.Option{{Value: "1", Label: "1"}}
	if _, err := f.Svc.CreateField("tim", "person", service.FieldInput{Label: salestest.Str("Seats"), Type: salestest.Str("select"), Options: &opts}); err != nil {
		t.Fatal(err)
	}
	seats := fs[0]
	seats.Fields = append(seats.Fields, model.FormField{Key: "seats", Label: "Seats", Type: model.FieldSelect, MapsTo: "person.seats",
		Options: []model.Option{{Value: "1", Label: "1"}, {Value: "2-5", Label: "2-5"}}})
	out.Reset()
	if err := loadFormsInto(context.Background(), f.Store, "tim", []model.Form{seats}, names[:1], true); err != nil ||
		!strings.Contains(out.String(), `warning: field seats: the option "2-5" is not among the options of the CRM field "Seats"`) {
		t.Fatalf("warning: %v\n%s", err, out.String())
	}

	if _, _, err := readForms(t.TempDir()); err == nil {
		t.Fatal("an empty directory")
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("slug: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readForms(dir); err == nil || !strings.Contains(err.Error(), "broken.yaml") {
		t.Fatalf("a broken file is named: %v", err)
	}
}

func TestCRMCommand(t *testing.T) {
	env := func(string) string { return "" }
	if err := run([]string{"crm"}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"crm", "nope"}, env, io.Discard); err == nil {
		t.Fatal("an unknown command")
	}
	if err := run([]string{"crm", "load-forms"}, env, io.Discard); err == nil || !strings.Contains(err.Error(), "--dir") {
		t.Fatalf("--dir is required: %v", err)
	}
	if err := run([]string{"crm", "load-forms", "--dir", "x"}, env, io.Discard); err == nil || !strings.Contains(err.Error(), "data repository") {
		t.Fatalf("the repository is required: %v", err)
	}
	if err := run([]string{"crm", "load-forms", "-h"}, env, io.Discard); err != nil {
		t.Fatalf("help: %v", err)
	}
}
