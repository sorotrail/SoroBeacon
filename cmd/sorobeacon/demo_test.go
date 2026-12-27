package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDemoReceiverPrintsDeliveredAlert(t *testing.T) {
	for name, value := range map[string]string{"number": `1234500000`, "string": `"1234500000"`} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			body := `{"event_name":"transfer","ledger":42,"tx_hash":"abc","payload":{"value":` + value + `}}`
			rec := httptest.NewRecorder()
			demoReceiver(&out).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))

			want := "ALERT  transfer  123.45 XLM  ledger 42  https://stellar.expert/explorer/testnet/tx/abc\n"
			if rec.Code != http.StatusOK || out.String() != want {
				t.Fatalf("code %d, output %q; want %q", rec.Code, out.String(), want)
			}
		})
	}
}

func TestDemoReceiverRejectsInvalidBody(t *testing.T) {
	var out bytes.Buffer
	rec := httptest.NewRecorder()
	demoReceiver(&out).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("nope")))
	if rec.Code != http.StatusBadRequest || out.Len() != 0 {
		t.Fatalf("code %d, output %q", rec.Code, out.String())
	}
}
