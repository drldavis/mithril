package service

import (
	"errors"
	"math"
	"net/mail"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/drldavis/mithril/internal/store"
)

type reportingContact struct{ Email, Phone, Name string }
type matchingLead struct {
	store.ReportingLead
	ContactEvidence reportingContact
}
type matchingPayment struct {
	store.ReportingPayment
	ContactEvidence reportingContact
}
type identityNode struct {
	contact reportingContact
	lead    *matchingLead
	payment *matchingPayment
}

func normalizeReportingContact(contact reportingContact, country string) reportingContact {
	email := strings.ToLower(strings.TrimSpace(contact.Email))
	if parsed, err := mail.ParseAddress(email); err != nil || parsed.Address != email {
		email = ""
	}
	phone := strings.Map(func(r rune) rune {
		if r == '+' || r >= '0' && r <= '9' {
			return r
		}
		if unicode.IsSpace(r) || strings.ContainsRune("()-.", r) {
			return -1
		}
		return '?'
	}, strings.TrimSpace(contact.Phone))
	if (country == "US" || country == "CA") && !strings.HasPrefix(phone, "+") {
		if len(phone) == 10 {
			phone = "+1" + phone
		} else if len(phone) == 11 && phone[0] == '1' {
			phone = "+" + phone
		}
	}
	if len(phone) < 9 || len(phone) > 16 || !strings.HasPrefix(phone, "+") || phone[1] == '0' || strings.ContainsAny(phone[1:], "+?") {
		phone = ""
	}
	return reportingContact{Email: email, Phone: phone, Name: strings.Join(strings.Fields(strings.ToLower(contact.Name)), " ")}
}

func buildDailyCohortResults(leads []matchingLead, payments []matchingPayment, location *time.Location, currency string, asOf time.Time) ([]store.ReportingDailyResult, error) {
	sort.Slice(leads, func(i, j int) bool { return leads[i].ID < leads[j].ID })
	sort.Slice(payments, func(i, j int) bool { return payments[i].ID < payments[j].ID })
	days := map[string]*store.ReportingDailyResult{}
	dayFor := func(at time.Time) *store.ReportingDailyResult {
		date := at.In(location).Format(time.DateOnly)
		if days[date] == nil {
			zero := int64(0)
			days[date] = &store.ReportingDailyResult{Date: date, Currency: currency, Revenue: &zero, Unverified: map[string]int64{}}
		}
		return days[date]
	}
	nodes := []identityNode{}
	for i := range leads {
		if leads[i].Source != "paid_form" {
			continue
		}
		contact := leads[i].ContactEvidence
		if contact.Email == "" && contact.Phone == "" {
			dayFor(leads[i].SubmittedAt).Unverified["missing_contact"]++
			continue
		}
		nodes = append(nodes, identityNode{contact: contact, lead: &leads[i]})
	}
	for i := range payments {
		if payments[i].Status == "COMPLETED" {
			nodes = append(nodes, identityNode{contact: payments[i].ContactEvidence, payment: &payments[i]})
		}
	}
	parents := make([]int, len(nodes))
	for i := range parents {
		parents[i] = i
	}
	var root func(int) int
	root = func(i int) int {
		for parents[i] != i {
			parents[i] = parents[parents[i]]
			i = parents[i]
		}
		return i
	}
	identities := map[string]int{}
	for i, node := range nodes {
		keys := []string{}
		if node.contact.Email != "" {
			keys = append(keys, "email:"+node.contact.Email)
		}
		if node.contact.Phone != "" {
			keys = append(keys, "phone:"+node.contact.Phone)
		}
		for _, key := range keys {
			if previous, ok := identities[key]; ok {
				parents[root(i)] = root(previous)
			} else {
				identities[key] = i
			}
		}
	}
	groups := map[int][]identityNode{}
	for i, node := range nodes {
		r := root(i)
		groups[r] = append(groups[r], node)
	}
	for _, group := range groups {
		var first time.Time
		var groupLeads []*matchingLead
		emails, phones, names := map[string]bool{}, map[string]bool{}, map[string]bool{}
		for _, node := range group {
			if node.contact.Email != "" {
				emails[node.contact.Email] = true
			}
			if node.contact.Phone != "" {
				phones[node.contact.Phone] = true
			}
			if node.contact.Name != "" {
				names[node.contact.Name] = true
			}
			if node.lead != nil {
				groupLeads = append(groupLeads, node.lead)
				if first.IsZero() || node.lead.SubmittedAt.Before(first) {
					first = node.lead.SubmittedAt
				}
			}
		}
		if len(groupLeads) == 0 {
			continue
		}
		reason := ""
		if len(emails) > 1 || len(phones) > 1 || len(names) > 1 {
			reason = "identity_conflict"
		}
		prior, uncertain, converted, mixed := false, false, false, false
		revenue := int64(0)
		for _, node := range group {
			if node.payment == nil {
				continue
			}
			payment := node.payment
			switch paymentOrder(payment.ReportingPayment, first, asOf) {
			case "prior":
				prior = true
			case "uncertain":
				uncertain = true
			case "later":
				converted = true
				if payment.Currency != currency {
					mixed = true
				} else {
					var err error
					revenue, err = addReportingMoney(revenue, payment.GrossAmount)
					if err != nil {
						return nil, err
					}
				}
			}
		}
		if reason == "" && prior {
			continue
		}
		if reason == "" && uncertain {
			reason = "uncertain_timing"
		}
		if reason != "" {
			for _, lead := range groupLeads {
				dayFor(lead.SubmittedAt).Unverified[reason]++
			}
			continue
		}
		day := dayFor(first)
		day.Verified++
		if converted {
			day.Converted++
		}
		if mixed {
			day.Revenue = nil
			day.RevenueReason = "mixed_currency"
		} else if day.Revenue != nil {
			amount, err := addReportingMoney(*day.Revenue, revenue)
			if err != nil {
				return nil, err
			}
			day.Revenue = &amount
		}
	}
	results := make([]store.ReportingDailyResult, 0, len(days))
	for _, day := range days {
		results = append(results, *day)
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Date < results[j].Date })
	return results, nil
}

func paymentOrder(payment store.ReportingPayment, lead, asOf time.Time) string {
	if payment.TimingBasis == "card_capture" && payment.CapturedAt != nil {
		if payment.CapturedAt.After(asOf) {
			return "future"
		}
		if payment.CapturedAt.Before(lead) {
			return "prior"
		}
		if payment.CapturedAt.After(lead) {
			return "later"
		}
		return "uncertain"
	}
	if payment.TimingBasis == "created_updated" && !payment.CreatedAt.IsZero() && !payment.UpdatedAt.Before(payment.CreatedAt) && !payment.UpdatedAt.After(asOf) {
		if payment.UpdatedAt.Before(lead) {
			return "prior"
		}
		if payment.CreatedAt.After(lead) {
			return "later"
		}
	}
	return "uncertain"
}
func addReportingMoney(a, b int64) (int64, error) {
	if a < 0 || b < 0 || b > math.MaxInt64-a {
		return 0, errors.New("invalid reporting amount")
	}
	return a + b, nil
}
