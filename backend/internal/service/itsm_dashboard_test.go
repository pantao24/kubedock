package service

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestITSMTicketPoolAndDashboard(t *testing.T) {
	s, _, q := scaleFixture(t)
	c := openScale(t, s, q)
	id := fmt.Sprintf("chg:%d", c.ID)
	list := func(actor, scope, category, status, query string) ITSMTicketList {
		t.Helper()
		m, ok := s.Authenticate("", actor)
		if !ok {
			t.Fatalf("missing actor %s", actor)
		}
		result, err := s.ListITSMTickets(t.Context(), m, scope, category, status, query)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	admin := list("zhangwei", "all", "", "", "")
	if !slices.ContainsFunc(admin.Tickets, func(t ITSMTicket) bool { return t.Category == "release_approval" }) ||
		!slices.ContainsFunc(admin.Tickets, func(t ITSMTicket) bool { return t.TicketID == id }) {
		t.Fatal(admin)
	}
	mine := list("xiaoming", "created_by_me", "k8s_change", "pending", "ORDER-API")
	if len(mine.Tickets) != 1 || mine.Tickets[0].CanApprove || mine.CreatedByMeCount != 1 || mine.PendingMineCount != 0 {
		t.Fatal(mine)
	}
	pending := list("limin", "pending_mine", "k8s_change", "pending", "")
	if len(pending.Tickets) != 1 || pending.PendingMineCount != 1 || !pending.Tickets[0].CanApprove {
		t.Fatal(pending)
	}
	s.mu.Lock()
	for i := range 6 {
		s.releases = append(s.releases, ReleaseRecord{ID: int64(100 + i), AppCode: "order-api", Status: "succeeded", CreatedAt: time.Now()})
	}
	s.releases = append(s.releases, ReleaseRecord{ID: 200, AppCode: "order-api", Status: "waiting_promote", CreatedAt: time.Now().Add(-time.Hour)})
	s.mu.Unlock()
	m, _ := s.Authenticate("", "limin")
	d, err := s.Dashboard(t.Context(), m)
	if err != nil || d.PendingTicketCount != 1 || len(d.PendingTickets) != 1 || len(d.RecentReleases) != 5 || d.RecentReleases[0].Status != "waiting_promote" || len(d.MyApps) == 0 {
		t.Fatal(d, err)
	}
}

func TestITSMRetriesFailedScale(t *testing.T) {
	s, _, q := scaleFixture(t)
	c := openScale(t, s, q)
	s.mu.Lock()
	d := s.clusterDeployers[c.ClusterID]
	delete(s.clusterDeployers, c.ClusterID)
	s.mu.Unlock()
	if failed := voteScale(t, s, c.ID, "limin"); failed.Status != "failed" {
		t.Fatal(failed)
	}
	s.mu.Lock()
	s.clusterDeployers[c.ClusterID] = d
	s.mu.Unlock()
	got, err := s.RetryITSMChange(t.Context(), c.ID, "xiaoming")
	if err != nil || got.Status != "succeeded" || len(got.Votes) != 1 {
		t.Fatal(got, err)
	}
	if _, err = s.RetryITSMChange(t.Context(), c.ID, "xiaoming"); err == nil {
		t.Fatal("succeeded change was retried")
	}
}

func TestITSMDecidesLiveRelease(t *testing.T) {
	s := newTestService()
	run := startProductionRun(t, s, true)
	id := fmt.Sprintf("%d:gate", run)
	if _, err := s.DecideITSMRelease(id, ChangeDecision{Decision: "approve"}, "xiaoming"); err == nil {
		t.Fatal("initiator approved own release")
	}
	for _, actor := range []string{"zhangwei", "chenhao"} {
		if _, err := s.DecideITSMRelease(id, ChangeDecision{Decision: "approve"}, actor); err != nil {
			t.Fatal(actor, err)
		}
	}
	waitForRun(t, s, run, "succeeded")
}
