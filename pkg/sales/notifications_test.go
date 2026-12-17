package sales

import "testing"

func reviews(scores ...int) []Review {
	var rs []Review
	for i, s := range scores {
		rs = append(rs, Review{By: string(rune('a' + i)), Score: s, At: "2026-12-0" + string(rune('1'+i))})
	}
	return rs
}

func TestReviewStatsOf(t *testing.T) {
	for _, tc := range []struct {
		name         string
		scores       []int
		avg, sd, med float64
		split, empty bool
	}{
		{name: "none", empty: true},
		{name: "one", scores: []int{4}, avg: 4, sd: 0, med: 4},
		{name: "agree", scores: []int{4, 5}, avg: 4.5, sd: 0.5, med: 4.5},
		{name: "split at one", scores: []int{1, 3}, avg: 2, sd: 1, med: 2, split: true},
		{name: "split wide", scores: []int{1, 5, 5}, avg: 3.67, sd: 1.89, med: 5, split: true},
		{name: "close three", scores: []int{3, 4, 4}, avg: 3.67, sd: 0.47, med: 4},
		{name: "unsorted four", scores: []int{5, 1, 4, 2}, avg: 3, sd: 1.58, med: 3, split: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := ReviewStatsOf(reviews(tc.scores...))
			if st.Count != len(tc.scores) {
				t.Fatalf("count %d", st.Count)
			}
			if tc.empty {
				if st.Average != nil || st.Stdev != nil || st.Median != nil || st.Split {
					t.Fatalf("no reviews, no numbers: %+v", st)
				}
				return
			}
			if *st.Average != tc.avg || *st.Stdev != tc.sd || *st.Median != tc.med || st.Split != tc.split {
				t.Fatalf("got avg %v sd %v median %v split %v", *st.Average, *st.Stdev, *st.Median, st.Split)
			}
		})
	}
}

func TestBlindReviews(t *testing.T) {
	rs := []Review{{By: "anna", Score: 5, At: "2026-12-02"}, {By: "bob", Score: 1, At: "2026-12-01"}}
	for _, tc := range []struct {
		login  string
		blind  bool
		others int
		mine   int
	}{
		{login: "carl", blind: true, others: 0},
		{login: "anna", others: 1, mine: 5},
		{login: "BOB", others: 1, mine: 1},
	} {
		mine, others, st, blind := BlindReviews(rs, tc.login)
		if blind != tc.blind || len(others) != tc.others || st.Count != 2 {
			t.Fatalf("%s: blind %v others %v stats %+v", tc.login, blind, others, st)
		}
		if tc.blind {
			if mine != nil || st.Average != nil {
				t.Fatalf("%s: a blind reviewer sees no scores: %+v %+v", tc.login, mine, st)
			}
			continue
		}
		if mine == nil || mine.Score != tc.mine || st.Average == nil || !st.Split {
			t.Fatalf("%s: mine %+v stats %+v", tc.login, mine, st)
		}
	}
}

func TestUpsertReview(t *testing.T) {
	rs := UpsertReview(nil, Review{By: "anna", Score: 3})
	rs = UpsertReview(rs, Review{By: "bob", Score: 2})
	rs = UpsertReview(rs, Review{By: "Anna", Score: 5, Comment: "better on reread"})
	if len(rs) != 2 || rs[0].Score != 5 || rs[0].Comment == "" || rs[1].By != "bob" {
		t.Fatalf("one review per reviewer, edited in place: %+v", rs)
	}
}

func TestMailPending(t *testing.T) {
	for _, tc := range []struct {
		n    Notification
		want bool
	}{
		{Notification{}, false},
		{Notification{Mail: true}, true},
		{Notification{Mail: true, MailedAt: "x"}, false},
		{Notification{Mail: true, MailAttempts: 3}, false},
		{Notification{Mail: true, MailAttempts: 2}, true},
	} {
		if got := tc.n.MailPending(3); got != tc.want {
			t.Fatalf("%+v: %v", tc.n, got)
		}
	}
}
