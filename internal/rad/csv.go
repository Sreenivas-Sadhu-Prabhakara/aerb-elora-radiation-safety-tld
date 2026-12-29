package rad

import (
	"encoding/csv"
	"fmt"
	"io"
)

// DoseCSVHeader is this tool's own column layout for the TLD log export. It is
// not a form prescribed by AERB or by any TLD service: check what your
// regulator or provider asks for before sending it anywhere.
var DoseCSVHeader = []string{
	"entry", "recorded_at_utc", "kind", "worker_id", "worker", "badge", "category_at_recording",
	"period", "event_date", "result", "whole_body_mSv", "lens_mSv", "skin_mSv", "extremity_mSv",
	"report_ref", "supersedes", "superseded_by", "reason", "note",
}

func optDose(d *Dose) string {
	if d == nil {
		return ""
	}
	return d.String()
}

// WriteBadgeCSV writes every TLD log entry, in recording order, with which
// entries are superseded and by what. Nothing is filtered out: the export is
// the whole log.
func WriteBadgeCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write(DoseCSVHeader); err != nil {
		return err
	}
	gone := r.supersededBadges()
	for _, b := range r.Badges {
		worker, _ := r.Worker(b.WorkerID)
		row := []string{
			fmt.Sprint(b.ID), b.RecordedAt.UTC().Format("2006-01-02T15:04:05Z"), b.Kind, fmt.Sprint(b.WorkerID),
			worker.Name, worker.BadgeNo, b.Category, b.PeriodLabel(), b.Date.String(), b.Result,
			"", optDose(b.Lens), optDose(b.Skin), optDose(b.Extremity), b.ReportRef,
			zeroBlank(b.Supersedes), zeroBlank(gone[b.ID]), b.Reason, b.Note,
		}
		if b.Kind == BadgeDose && b.Result != ResultLost {
			row[10] = b.WholeBody.String()
		}
		for i, cell := range row {
			row[i] = safeCell(cell)
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func zeroBlank(n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

// safeCell stops a spreadsheet from running typed text as a formula.
func safeCell(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@') {
		return "'" + s
	}
	return s
}
