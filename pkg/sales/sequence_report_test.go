package sales

import (
	"reflect"
	"testing"
	"time"
)

func TestStepReport(t *testing.T) {
	pb := Playbook{ID: "multi", Steps: []Step{{ID: "view"}, {ID: "email1"}, {ID: "call"}}}
	seqs := []Sequence{
		{CompanyID: "c1", Playbook: "multi", History: []SeqEvent{
			{Kind: "task", Step: "view", PersonID: "a"}, {Kind: "task", Step: "view", PersonID: "b"},
			{Kind: "draft", Step: "email1", PersonID: "a"}, {Kind: "draft", Step: "email1", PersonID: "a"}, // a second round
			{Kind: "stopped", PersonID: "a"},
		}},
		{CompanyID: "c2", Playbook: "multi", History: []SeqEvent{{Kind: "task", Step: "view", PersonID: "a"}, {Kind: "task", Step: "gone", PersonID: "a"}}},
		{CompanyID: "c3", Playbook: "other", History: []SeqEvent{{Kind: "task", Step: "view", PersonID: "z"}}},
	}
	drafts := []Draft{
		{Playbook: "multi", Step: "email1", Status: DraftSent, Reply: ReplyReply},
		{Playbook: "multi", Step: "email1", Status: DraftSent, Reply: ReplyNegative},
		{Playbook: "multi", Step: "email1", Status: DraftSent, Reply: ReplyBounce},
		{Playbook: "multi", Step: "email1", Status: DraftSent, Reply: ReplyOutOfOffice},
		{Playbook: "multi", Step: "email1", Status: DraftWaiting},
	}
	got := StepReport([]Playbook{pb}, seqs, drafts)
	want := []StepStat{
		{Playbook: "multi", Step: "view", Reached: 3},
		{Playbook: "multi", Step: "email1", Reached: 1, Sent: 4, Replied: 2, Negative: 1, Bounced: 1},
		{Playbook: "multi", Step: "call"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestAnswers(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	seqs := []Sequence{{CompanyID: "c1", Playbook: "multi", StartedAt: "2026-12-01"}}
	drafts := []Draft{
		{ID: "d1", CompanyID: "c1", PersonID: "a", Playbook: "multi", Step: "email1", Subject: "Acme and Cozystack", Reply: ReplyReply, ReplyAt: "2026-12-10"},
		{ID: "d2", CompanyID: "c1", PersonID: "b", Playbook: "multi", Step: "email1", Reply: ReplyBounce, ReplyAt: "2026-12-12"},
		{ID: "d3", CompanyID: "c1", PersonID: "c", Playbook: "multi", Step: "email1"},                                           // no answer
		{ID: "d4", CompanyID: "c1", PersonID: "c", Playbook: "multi", Step: "email1", Reply: ReplyReply, ReplyAt: "2026-08-01"}, // too old
	}
	people := []Person{{ID: "a", CompanyID: "c1"}, {ID: "l", CompanyID: "c1"}, {ID: "x", CompanyID: "c9"}}
	touches := []Touch{
		{ID: "t1", Kind: TouchReplied, PersonID: "l", At: "2026-12-14", Note: "LinkedIn: let's talk"},
		{ID: "t2", Kind: TouchReplied, PersonID: "a", CompanyID: "c1", At: "2026-12-10", By: "aemarket", Note: "Email reply: Acme"}, // the executor's own
		{ID: "t3", Kind: TouchReplied, PersonID: "l", At: "2026-11-20"},                                                             // before the start
		{ID: "t4", Kind: TouchReplied, PersonID: "x", At: "2026-12-14"},                                                             // no sequence there
		{ID: "t5", Kind: TouchMessage, PersonID: "l", At: "2026-12-15"},                                                             // ours
	}
	got := Answers(seqs, drafts, touches, people, now)
	want := []Answer{
		{At: "2026-12-14", Kind: AnswerLogged, CompanyID: "c1", PersonID: "l", Playbook: "multi", Text: "LinkedIn: let's talk", TouchID: "t1"},
		{At: "2026-12-12", Kind: AnswerBounce, CompanyID: "c1", PersonID: "b", Playbook: "multi", Step: "email1", DraftID: "d2"},
		{At: "2026-12-10", Kind: AnswerReply, CompanyID: "c1", PersonID: "a", Playbook: "multi", Step: "email1", Text: "Acme and Cozystack", DraftID: "d1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
