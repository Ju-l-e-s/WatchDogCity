package main

import (
	"github.com/watchdog/dispatcher"
	"strings"
	"testing"
	"time"
)

func TestEnrollmentRequiresFirstDiscoveryAndReliableDate(t *testing.T) {
	now := time.Date(2027, 2, 10, 16, 0, 0, 0, time.UTC)
	p := dispatcher.Policy{Mode: dispatcher.Auto, Version: "v2", ID: "period", From: now.Add(-3 * 24 * time.Hour), Until: now.Add(10 * 24 * time.Hour), List: 2}
	for _, tc := range []struct {
		date        string
		trusted, ok bool
	}{{"2027-02-08", true, true}, {"2026-12-14", true, false}, {"2027-02-08", false, false}, {"2027-02-14", true, false}} {
		c := CouncilListing{Date: tc.date, Unambiguous: tc.trusted, Category: "Conseil municipal"}
		in := buildCouncilUpdateInput("c", c, []string{"D01.pdf"}, 0, now)
		enroll(in, c, p, now)
		if strings.Contains(*in.UpdateExpression, "newsletter_policy") != tc.ok || strings.Contains(*in.ConditionExpression, "attribute_not_exists(council_id)") != tc.trusted {
			t.Fatal(tc)
		}
	}
}
