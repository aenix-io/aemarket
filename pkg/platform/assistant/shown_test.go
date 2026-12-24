package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// TestHiddenInput: the test product reads its input loosely, as a product
// may; the platform still refuses what the tool does not describe, when a
// change is proposed and again when it is applied.
func TestHiddenInput(t *testing.T) {
	a, tp, _ := newTest(t)
	cs := connect(t, a, tp, editor)
	for _, in := range []string{
		`{"subject":"x","owner":"bob"}`, `{"Subject":"x"}`, `{"subject":"x","SUBJECT":"y"}`, `{"subject":7}`, `[]`, `null`,
	} {
		if out, fail := call(t, cs, "assistant_propose_create_task", `{"input":`+in+`}`); fail == "" {
			t.Errorf("%s was accepted: %v", in, out)
		}
	}
	if list, _ := a.Proposals(editor, ""); len(list) != 0 {
		t.Fatalf("a refused proposal is in the inbox: %+v", list)
	}
	// One that an earlier version let in.
	p, err := a.propose(editor, "action:create_task", "Create the task x", "", nil, json.RawMessage(`{"subject":"x","owner":"bob"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ApplyProposal(t.Context(), editor, p.ID); err == nil || len(tp.tasks) != 0 {
		t.Errorf("it was applied: %v, tasks %v", err, tp.tasks)
	}
}

// TestDetailsSayEverything: the parts of a change that its one sentence
// leaves out are listed under it.
func TestDetailsSayEverything(t *testing.T) {
	a, tp, _ := newTest(t)
	cs := connect(t, a, tp, editor)
	for _, c := range []struct {
		tool, in string
		want     []string
	}{
		{"assistant_propose_prefs", `{"summary":"Tidy up","patch":{"landing":"/crm/deals","hidden":[],"density":"compact","screens":{"deals":{"filters":{"owner":"all"},"columns":["title","amount"],"field_order":["stage"]}}}}`,
			[]string{"First screen: Deals", "Hidden in the sidebar: none", "Density: compact", "Deals, Owner: Everyone's", "columns: ", "order of the fields: "}},
		{"assistant_propose_prefs", `{"summary":"Tidy up","patch":{"landing":"","density":"","pinned":[],"screens":{"deals":null}}}`,
			[]string{"First screen: as usual", "Density: as usual", "Pinned in the sidebar: none", "Deals: without defaults of your own"}},
		{"assistant_propose_rule", `{"rule":{"id":"big","name":"Something","event":"deal.moved","conditions":[{"field":"amount","op":"gt","value":5},{"field":"stage","op":"notempty"}]}}`,
			[]string{"When: A deal moves", "amount gt 5", "stage notempty"}},
		{"assistant_propose_dashboard", strings.Replace(dashJSON, `"dashboard":{`, `"dashboard":{"filters":[{"field":"owner","op":"eq","value":"me"}],`, 1),
			[]string{"Every widget shows only: owner eq me"}},
	} {
		if _, fail := call(t, cs, c.tool, c.in); fail != "" {
			t.Fatalf("%s: %s", c.tool, fail)
		}
		list, err := a.Proposals(editor, StatusPending)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range c.want {
			if !slices.ContainsFunc(list[0].Details, func(s string) bool { return strings.Contains(s, want) }) {
				t.Errorf("%s does not say %q: %q", c.tool, want, list[0].Details)
			}
		}
	}
	if s := dashboardWords("Create", Dashboard{Name: "Mine", Pinned: true}); !strings.Contains(s, "pinned to the sidebar") {
		t.Error(s)
	}
}
