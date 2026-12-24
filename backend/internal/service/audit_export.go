package service

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type AuditExportFilter struct {
	Actor, Action, Status string
}

func WriteAuditExport(w io.Writer, logs []AuditLog, filter AuditExportFilter, format string) error {
	filtered := make([]AuditLog, 0, len(logs))
	for _, item := range logs {
		if (filter.Actor == "" || item.Actor == filter.Actor) &&
			(filter.Action == "" || item.Action == filter.Action) &&
			(filter.Status == "" || item.Status == filter.Status) {
			filtered = append(filtered, item)
		}
	}
	switch format {
	case "json":
		return json.NewEncoder(w).Encode(filtered)
	case "csv":
		if _, err := io.WriteString(w, "\ufeff"); err != nil {
			return err
		}
		out := csv.NewWriter(w)
		if err := out.Write([]string{"id", "actor", "role", "action", "resource", "status", "detail", "created_at"}); err != nil {
			return err
		}
		for _, item := range filtered {
			row := []string{strconv.FormatInt(item.ID, 10), item.Actor, string(item.Role), item.Action, item.Resource, item.Status, item.Detail, item.CreatedAt.Format(time.RFC3339Nano)}
			for i, cell := range row {
				trimmed := strings.TrimLeftFunc(cell, unicode.IsSpace)
				if (trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0]))) || strings.HasPrefix(cell, "\t") || strings.HasPrefix(cell, "\r") || strings.HasPrefix(cell, "\n") {
					row[i] = "'" + cell
				}
			}
			if err := out.Write(row); err != nil {
				return err
			}
		}
		out.Flush()
		return out.Error()
	default:
		return fmt.Errorf("unsupported audit export format %q", format)
	}
}
