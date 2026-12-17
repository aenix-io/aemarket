package pdimport

import (
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func TestStageKind(t *testing.T) {
	cases := map[string]sales.StageKind{
		"Declined": sales.StageLost, "Lost": sales.StageLost, " lost ": sales.StageLost,
		"Клиент": sales.StageOpen, "Active partner": sales.StageOpen, "Won / Opportunity": sales.StageOpen,
		"Предложение сделано": sales.StageOpen, "": sales.StageOpen,
	}
	for name, want := range cases {
		if got := StageKind(name); got != want {
			t.Errorf("StageKind(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestStageProbabilities(t *testing.T) {
	def := []PDStage{{DealProbability: 100}, {DealProbability: 100}}
	set := []PDStage{{DealProbability: 10}, {DealProbability: 100}}
	cases := []struct {
		p      PDPipeline
		stages []PDStage
		want   bool
	}{
		{PDPipeline{DealProbability: true}, set, true},
		{PDPipeline{DealProbability: true}, def, false},
		{PDPipeline{DealProbability: false}, set, false},
		{PDPipeline{DealProbability: true}, nil, false},
	}
	for i, c := range cases {
		if got := StageProbabilities(c.p, c.stages); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestLostReason(t *testing.T) {
	cases := []struct {
		text    string
		partner bool
		want    string
	}{
		{"не выходят на связь", false, "No response"},
		{"не выходит на связь", false, "No response"},
		{"Не выходит на связь + слабый лид", false, "No response"},
		{"Не выходит на контакт, больше нет лидов.", false, "No response"},
		{"Потенциальный партнер. Не выходит на связь.", false, "No response"},
		{"не отвечает долго", false, "No response"},
		{"дубль", false, "Duplicate"},
		{"Дубль", false, "Duplicate"},
		{"double", false, "Duplicate"},
		{"тест", false, "Test"},
		{"Test", false, "Test"},
		{"тестовый лид", false, "Test"},
		{"нерелеватный лид", false, "Not a fit"},
		{"Нерелеватный лид", false, "Not a fit"},
		{"низкий приоритет, нерелеватный лид", false, "Not a fit"},
		{"Нерелевантный рынок", false, "Not a fit"},
		{"Declined", true, "Partner declined"},
		{"declined", false, "Not a fit"},
		{"Остановились на другом решении", false, "Chose a competitor"},
		{"Низкий бюджет + выбрал другого провайдера", false, "Chose a competitor"},
		{"пока на холде - ушел человек", false, "Timing"},
		{"не лид, пока нет бюджета", false, "No budget"},
		{"Скаммеры", false, "Not a fit"},
		{"n/a", false, "Other"},
		{"testing the waters", false, "Other"},
		{"", false, ""},
		{"  ", true, ""},
	}
	lists := sales.DefaultLists().LostReasons
	for _, c := range cases {
		got := LostReason(c.text, c.partner)
		if got != c.want {
			t.Errorf("LostReason(%q, %v) = %q, want %q", c.text, c.partner, got, c.want)
		}
		if got == "" {
			continue
		}
		found := false
		for _, l := range lists {
			found = found || l == got
		}
		if !found {
			t.Errorf("%q is not on the managed list", got)
		}
	}
}

func TestSourceAndDealType(t *testing.T) {
	cases := []struct{ pipeline, origin, source, dealType string }{
		{"Inbound — Discovery", "", "inbound", ""},
		{"Inbound — Architecture Review", "ManuallyCreated", "inbound", ""},
		{"Dream 100", "", "dream100", ""},
		{"Интеграторы", "", "integrator", ""},
		{"Partner Program", "", "partner", "partner"},
		{"NVIDIA Партнеры ", "", "partner", "partner"},
		{"Cozystack Tour 2026", "WebForms", "event", "event"},
		{"AenixCon 2026 CFP", "WebForms", "event", "event"},
		{"Course Enrollment", "", "training", "training"},
		{"Worldwide ", "WebForms", "inbound", ""},
		{"CIS ", "ManuallyCreated", "other", ""},
		{"", "API", "other", ""},
	}
	for _, c := range cases {
		if got := Source(c.pipeline, c.origin); got != c.source {
			t.Errorf("Source(%q, %q) = %q, want %q", c.pipeline, c.origin, got, c.source)
		}
		if got := DealType(c.pipeline); got != c.dealType {
			t.Errorf("DealType(%q) = %q, want %q", c.pipeline, got, c.dealType)
		}
	}
}

func TestFieldType(t *testing.T) {
	cases := map[string]sales.FieldType{
		"varchar": sales.FieldText, "varchar_auto": sales.FieldText, "text": sales.FieldTextarea, "enum": sales.FieldSelect,
		"set": sales.FieldMultiselect, "date": sales.FieldDate, "double": sales.FieldNumber, "int": sales.FieldNumber,
		"monetary": sales.FieldMoney, "phone": sales.FieldPhone, "address": sales.FieldTextarea, "org": sales.FieldCompany,
		"people": sales.FieldPerson, "user": sales.FieldText, "boolean": sales.FieldCheckbox, "time": sales.FieldText,
		"varchar_options": sales.FieldSelect,
	}
	for pd, want := range cases {
		if got, ok := FieldType(pd); got != want || !ok {
			t.Errorf("FieldType(%q) = %q %v, want %q", pd, got, ok, want)
		}
	}
	if got, ok := FieldType("weird"); got != sales.FieldText || ok {
		t.Errorf("unknown: %q %v", got, ok)
	}
}

func TestActivityKind(t *testing.T) {
	for _, k := range []string{"call", "meeting", "task", "deadline", "email", "lunch"} {
		if got, ok := ActivityKind(k); string(got) != k || !ok {
			t.Errorf("ActivityKind(%q) = %q %v", k, got, ok)
		}
	}
	if got, ok := ActivityKind("workshop"); got != sales.ActivityTask || ok {
		t.Errorf("custom: %q %v", got, ok)
	}
}

func TestTimes(t *testing.T) {
	cases := map[string][2]string{
		"2026-04-09T15:54:51Z":     {"2026-04-09T15:54:51Z", "2026-04-09"},
		"2026-12-17T17:09:56.000Z": {"2026-12-17T17:09:56Z", "2026-12-17"},
		"2026-04-05 18:24:58":      {"2026-04-05T18:24:58Z", "2026-04-05"},
		"2026-08-06":               {"2026-08-06T00:00:00Z", "2026-08-06"},
		"":                         {"", ""},
		"soon":                     {"", ""},
	}
	for in, want := range cases {
		if got := Stamp(in); got != want[0] {
			t.Errorf("Stamp(%q) = %q", in, got)
		}
		if got := Day(in); got != want[1] {
			t.Errorf("Day(%q) = %q", in, got)
		}
	}
	if clock("08:00:00") != "08:00" || clock("7") != "" || minutes("01:15") != 75 || minutes("00:30:00") != 30 || minutes("x") != 0 {
		t.Error("clock or minutes")
	}
}

func TestMIMEType(t *testing.T) {
	cases := map[string]string{"a.PNG": "image/png", "b.pdf": "application/pdf", "c.ics": "text/calendar",
		"d.jpeg": "image/jpeg", "noext": "application/octet-stream"}
	for in, want := range cases {
		if got := MIMEType(in); got != want {
			t.Errorf("MIMEType(%q) = %q", in, got)
		}
	}
}

func TestDefaultProbabilities(t *testing.T) {
	st := []PDStage{{ID: 1, Name: "Contact"}, {ID: 2, Name: "Demo"}, {ID: 3, Name: "Proposal"}, {ID: 4, Name: "Negotiation"}, {ID: 5, Name: "Lost"}}
	got := DefaultProbabilities(st)
	want := map[Int]int{1: 10, 2: 35, 3: 65, 4: 90, 5: 0}
	for id, p := range want {
		if got[id] != p {
			t.Errorf("stage %d: %d, want %d", id, got[id], p)
		}
	}
	if one := DefaultProbabilities(st[:1]); one[1] != 50 {
		t.Errorf("a single open stage: %d", one[1])
	}
}
