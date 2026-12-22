package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sorotrail/sorobeacon/internal/notify"
	"github.com/sorotrail/sorobeacon/internal/stellar"
	"github.com/sorotrail/sorobeacon/internal/store"
)

// triggerRequest is the shape accepted by the /api/v1/triggers endpoint.
type triggerRequest struct {
	MonitorID int64  `json:"monitor_id"`
	Event     []byte `json:"event"`
	Source    string `json:"source,omitempty"`
}

// triggerResponse is the response shape.
type triggerResponse struct {
	AlertID int64  `json:"alert_id,omitempty"`
	Note    string `json:"note,omitempty"`
}

// triggerHandler accepts an external event and creates an alert, evaluating
// rules against the event and dispatching matching alerts through the monitor's
// channels.
func (s *Server) triggerHandler(w http.ResponseWriter, r *http.Request) {
	if !s.a.Enabled() {
		writeErr(w, r, http.StatusUnauthorized, "authentication required")
		return
	}

	var req triggerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, r, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	// Basic validation
	if req.MonitorID <= 0 {
		writeValidation(w, r, []FieldError{{Field: "monitor_id", Reason: "monitor_id is required"}})
		return
	}
	m, err := s.store.GetMonitor(r.Context(), req.MonitorID)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// Fetch the monitor's enabled rules from the store.
	rules, err := s.store.ListRules(r.Context(), req.MonitorID, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	// Decode the event using the stellar decoder. The event may be in the RPC's
	// xdrFormat:"json" (topicJson/valueJson) or base64 XDR (topic/value) format.
	var ev *stellar.DecodedEvent
	{
		var event stellar.Event
		if err := json.Unmarshal(req.Event, &event); err != nil {
			writeErr(w, r, http.StatusBadRequest, "invalid event JSON: "+err.Error())
			return
		}
		decoded, err := stellar.DefaultDecoder{}.DecodeEvent(r.Context(), event)
		if err != nil {
			writeErr(w, r, http.StatusBadRequest, "failed to decode event: "+err.Error())
			return
		}
		ev = decoded
	}

	// Build the alert payload map (same format as the poller uses).
	body := map[string]any{
		"contract_id":      ev.ContractID,
		"event_name":       ev.EventName(),
		"ledger":           ev.Ledger,
		"ledger_closed_at": ev.LedgerClosedAt,
		"tx_hash":          ev.TxHash,
		"topics":           ev.Topics,
		"value":            ev.Value,
	}
	if ev.Fields != nil {
		body["fields"] = ev.Fields
	}
	payload, err := json.Marshal(body)
	if err != nil {
		writeErr(w, r, http.StatusInternalServerError, "failed to marshal payload: "+err.Error())
		return
	}

	// Evaluate every enabled rule of the monitor against the event.
	// Track alert IDs and their corresponding rule types for dispatch.
	type alertRule struct {
		alertID int64
		ruleType string
	}
	var alertRuleMap []alertRule
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		matched, err := s.registry.Evaluate(r.Context(), rule.Type, ev, rule.Params)
		if err != nil {
			s.log.Warn("rule evaluation failed",
				"rule_id", rule.ID, "monitor_id", m.ID, "rule_type", rule.Type, "err", err)
			continue
		}
		if !matched {
			continue
		}

		// Create the alert via the store (handles dedup, cooldown, retention).
		alert := &store.Alert{
			MonitorID:   m.ID,
			RuleID:      rule.ID,
			EventID:     ev.ID,
			Payload:     payload,
			Ledger:      ev.Ledger,
			LedgerClosedAt: ev.LedgerClosedAt,
			Severity:    rule.Severity,
			Network:     m.Network,
			Backfilled:  false,
		}
		outcome, err := s.store.CreateAlert(r.Context(), alert)
		if err != nil {
			s.log.Error("create alert",
				"rule_id", rule.ID, "event_id", ev.ID, "err", err)
			continue
		}
		switch outcome {
		case store.AlertDuplicate:
			// Already fired for this event; skip dispatch but note the ID.
			s.log.Info("alert duplicate, skipped dispatch",
				"rule_id", rule.ID, "event_id", ev.ID)
			fallthrough
		case store.AlertSuppressed:
			// Counted by the store; logged so an operator can see the rule is
			// firing far more often than it is alerting.
			s.log.Info("alert suppressed by cooldown",
				"rule_id", rule.ID, "event_id", ev.ID)
			fallthrough
		default:
			alertRuleMap = append(alertRuleMap, alertRule{alertID: alert.ID, ruleType: rule.Type})
		}
	}

	// Dispatch created alerts through the monitor's channels.
	for _, ar := range alertRuleMap {
		alert, err := s.store.GetAlert(r.Context(), ar.alertID)
		if err != nil {
			s.log.Error("get alert for dispatch",
				"alert_id", ar.alertID, "err", err)
			continue
		}
		// Dispatch using the decoded event data for fields we know directly.
		s.dispatcher.Dispatch(r.Context(), notify.Alert{
			ID:               alert.ID,
			MonitorID:        alert.MonitorID,
			MonitorName:      m.Name,
			RuleID:           alert.RuleID,
			RuleType:         ar.ruleType,
			EventID:          alert.EventID,
			ContractID:       ev.ContractID,
			EventName:        ev.EventName(),
			Ledger:           alert.Ledger,
			TxHash:           ev.TxHash,
			Payload:          alert.Payload,
			Enrichment:       alert.Enrichment,
			CreatedAt:        alert.CreatedAt,
			Severity:         string(alert.Severity),
			RunbookURL:       alert.RunbookURL,
			ResponseGuidance: alert.ResponseGuidance,
		})
	}

	if len(alertRuleMap) == 0 {
		writeJSON(w, http.StatusOK, triggerResponse{
			Note: "no rules matched the event",
		})
		return
	}
	writeJSON(w, http.StatusOK, triggerResponse{
		AlertID: alertRuleMap[0].alertID,
		Note:    fmt.Sprintf("created %d alert(s)", len(alertRuleMap)),
	})
}