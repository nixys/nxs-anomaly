package store

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSMSReservationOnceAcrossWorkers(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := t.Context()
	id := fmt.Sprintf("qa-sms-%d", time.Now().UnixNano())
	defer func() {
		if _, err := s.pool.Exec(ctx, "DELETE FROM nxs_sms_dispatch WHERE notification=$1", id); err != nil {
			t.Error(err)
		}
	}()
	var started atomic.Int32
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			r, err := s.ReserveSMS(ctx, id, SMSLimits{})
			if err != nil {
				t.Error(err)
				return
			}
			if r.Status == "new" {
				started.Add(1)
			} else if r.Status != "reserved" {
				t.Error(r.Status)
			}
		})
	}
	wg.Wait()
	if started.Load() != 1 {
		t.Fatal("duplicate send authorization", started.Load())
	}
	if r, err := s.ReserveSMS(ctx, id+"-over", SMSLimits{Count: 1}); err != nil || r.Status != "limit" {
		t.Fatal(r, err)
	}
	if err := s.RecordSMS(ctx, id, SMSDispatch{Status: "accepted", Receipt: "order"}, 1.25); err != nil {
		t.Fatal(err)
	}
	r, err := s.ReserveSMS(ctx, id, SMSLimits{Count: 1})
	if err != nil || r.Receipt != "order" || r.Status != "accepted" {
		t.Fatal(r, err)
	}
	r.Status = "delivered"
	if err := s.RecordSMS(ctx, id, r, 0); err != nil {
		t.Fatal(err)
	}
	var cost float64
	if err := s.pool.QueryRow(ctx, "SELECT cost FROM nxs_sms_dispatch WHERE notification=$1", id).Scan(&cost); err != nil || cost != 1.25 {
		t.Fatal(cost, err)
	}
}

func TestSMSMonthlyBudgetAcrossWorkers(t *testing.T) {
	s := newRateLimitTestStore(t)
	ctx := t.Context()
	prefix := fmt.Sprintf("qa-budget-%d-", time.Now().UnixNano())
	defer func() {
		if _, err := s.pool.Exec(ctx, "DELETE FROM nxs_sms_dispatch WHERE notification LIKE $1", prefix+"%"); err != nil {
			t.Error(err)
		}
	}()
	limits := SMSLimits{BudgetKopecks: 300, ReserveKopecks: 125}
	var wg sync.WaitGroup
	grants := make(chan string, 24)
	for i := range 24 {
		wg.Go(func() {
			id := fmt.Sprintf("%s%d", prefix, i)
			r, err := s.ReserveSMS(ctx, id, limits)
			if err != nil {
				t.Error(err)
				return
			}
			switch r.Status {
			case "new":
				grants <- id
			case "limit":
			default:
				t.Error(r.Status)
			}
		})
	}
	wg.Wait()
	close(grants)
	if len(grants) != 2 {
		t.Fatal("unexpected grants", len(grants))
	}
	id := <-grants
	if err := s.RecordSMS(ctx, id, SMSDispatch{Status: "accepted", Receipt: "order"}, 2.51); err != nil {
		t.Fatal(err)
	}
	limits.BudgetKopecks = 500
	if r, err := s.ReserveSMS(ctx, prefix+"more", limits); err != nil || r.Status != "limit" {
		t.Fatal(r, err)
	}
	if r, err := s.ReserveSMS(ctx, id, limits); err != nil || r.Receipt != "order" {
		t.Fatal(r, err)
	}
}
