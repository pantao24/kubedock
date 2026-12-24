package service

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestAuditExport(t *testing.T) {
	logs := []AuditLog{{ID: 8, Actor: "=actor", Action: "-action", Status: "allowed", Resource: "+resource", Detail: "@detail\n中文"}, {ID: 9, Status: "blocked"}}
	for _, format := range []string{"json", "csv"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteAuditExport(&buf, logs, AuditExportFilter{Actor: "=actor", Action: "-action", Status: "allowed"}, format); err != nil {
				t.Fatal(err)
			}
			if format == "json" {
				var got []AuditLog
				if err := json.Unmarshal(buf.Bytes(), &got); err != nil || !reflect.DeepEqual(got, logs[:1]) {
					t.Fatalf("JSON got %#v: %v", got, err)
				}
				return
			}
			if !strings.HasPrefix(buf.String(), "\ufeff") {
				t.Fatal("missing BOM")
			}
			rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(buf.String(), "\ufeff"))).ReadAll()
			want := []string{"8", "'=actor", "", "'-action", "'+resource", "allowed", "'@detail\n中文", "0001-01-01T00:00:00Z"}
			if err != nil || len(rows) != 2 || !reflect.DeepEqual(rows[1], want) {
				t.Fatalf("CSV got %#v: %v", rows, err)
			}
		})
	}
}
