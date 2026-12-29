package rad

import (
	"errors"
	"fmt"
	"strings"
)

// Every statutory figure this tool uses is in this one file. Each is a default
// the operator can change under Settings, and each change is written to the
// change log. Until the operator confirms the limits, every dose verdict is
// stamped DRAFT.

// SourceDoseLimits is where the dose limits come from. AERB's order on dose
// limits (Ref. CH/AERB/ITSD/125/2011/1507, 27 April 2011, issued under rule 15
// of the Atomic Energy (Radiation Protection) Rules, 2004) is restated as an
// appendix of the AERB safety guide AERB/RF/SG/XGE of December 2025. That guide
// is written for X-ray equipment used in research, education, inspection and
// analysis, not medical use, so the limits are cited as AERB's general limits.
const SourceDoseLimits = "AERB order on dose limits, Ref. CH/AERB/ITSD/125/2011/1507 of 27 April 2011, as restated in AERB safety guide AERB/RF/SG/XGE (December 2025), Appendix — https://aerb.gov.in/storage/uploads/documents/regdocTyjvJ.pdf (read 29 December 2026)"

// SourceQA is where the QA interval comes from.
const SourceQA = "AERB, Regulatory requirements for diagnostic radiology facilities (2017): QA at least once in two years and after repairs — https://aerb.gov.in/images/PDF/DiagnosticRadiology/3.4.1-Regulatory-requirements-for-diagnostic-radiology-facilities.pdf (law check of 22 December 2026)"

// DefaultActAndRules names the governing law as editable text. The SHANTI Act
// 2025 received assent on 20 December 2025; its rules were still in draft when
// this tool was written and AERB's pages still cited the 2004 rules.
const DefaultActAndRules = "Atomic Energy (Radiation Protection) Rules, 2004 and AERB's directions under them; the SHANTI Act, 2025 (assent 20 December 2025) gives AERB a statutory footing and its rules were in draft as of December 2026 — check current rules"

// Limits are the dose limits, all in µSv, all per calendar year unless named
// otherwise. AERB: "Calendar year should be used for all prescribed dose
// limits", and the five-year average is "calculated on a sliding scale of five
// years".
type Limits struct {
	WorkerYear      Dose `json:"workerYear"`      // effective dose in any one year: 30 mSv
	WorkerFiveYear  Dose `json:"workerFiveYear"`  // 20 mSv/yr averaged over five consecutive years: 100 mSv in any five
	WorkerLens      Dose `json:"workerLens"`      // lens of the eye: 150 mSv a year
	WorkerSkin      Dose `json:"workerSkin"`      // skin: 500 mSv a year
	WorkerExtremity Dose `json:"workerExtremity"` // hands and feet: 500 mSv a year

	TraineeYear      Dose `json:"traineeYear"`      // apprentices and trainees aged 16 to 18: 6 mSv a year
	TraineeLens      Dose `json:"traineeLens"`      // 50 mSv a year
	TraineeSkin      Dose `json:"traineeSkin"`      // 150 mSv a year
	TraineeExtremity Dose `json:"traineeExtremity"` // 150 mSv a year

	Pregnancy Dose `json:"pregnancy"` // embryo/foetus, once pregnancy is declared: 1 mSv for the rest of the pregnancy
}

// DefaultLimits are AERB's figures as read on 29 December 2026.
func DefaultLimits() Limits {
	return Limits{
		WorkerYear: MSv(30), WorkerFiveYear: MSv(100), WorkerLens: MSv(150), WorkerSkin: MSv(500), WorkerExtremity: MSv(500),
		TraineeYear: MSv(6), TraineeLens: MSv(50), TraineeSkin: MSv(150), TraineeExtremity: MSv(150),
		Pregnancy: MSv(1),
	}
}

// Validate refuses a limit of nought or less, which would make every dose an
// exceedance, or no dose one at all if negative arithmetic slipped through.
func (l Limits) Validate() error {
	for name, v := range l.named() {
		if v <= 0 {
			return fmt.Errorf("the limit %q must be more than 0 mSv", name)
		}
	}
	if l.TraineeYear > l.WorkerYear {
		return errors.New("the trainee yearly limit is higher than the worker limit: check the figures")
	}
	return nil
}

func (l Limits) named() map[string]Dose {
	return map[string]Dose{
		"worker, any one year": l.WorkerYear, "worker, any five consecutive years": l.WorkerFiveYear,
		"worker, lens of the eye": l.WorkerLens, "worker, skin": l.WorkerSkin, "worker, hands and feet": l.WorkerExtremity,
		"trainee, a year": l.TraineeYear, "trainee, lens of the eye": l.TraineeLens, "trainee, skin": l.TraineeSkin,
		"trainee, hands and feet": l.TraineeExtremity, "declared pregnancy, rest of pregnancy": l.Pregnancy,
	}
}

// AllowedBadgeMonths are the monitoring-period lengths that divide a calendar
// year evenly, so that no period straddles two years and every year's total is
// the sum of whole periods.
var AllowedBadgeMonths = []int{1, 2, 3, 4, 6, 12}

// Settings is everything the operator can set.
type Settings struct {
	Facility    string `json:"facility"`
	RSO         string `json:"rso"`
	ActAndRules string `json:"actAndRules"`
	Limits      Limits `json:"limits"`

	// LimitsConfirmedOn is the day the operator confirmed the limits against
	// the current AERB documents. Zero means not confirmed: every dose verdict
	// is then a draft. Any change to the limits clears it.
	LimitsConfirmedOn Date   `json:"limitsConfirmedOn"`
	LimitsConfirmedBy string `json:"limitsConfirmedBy"`

	// BadgeMonths is the TLD monitoring period. The catalog entry says
	// quarterly; the service interval was not settled by the law check, so it is
	// the operator's own setting — check it with the TLD service provider.
	BadgeMonths int `json:"badgeMonths"`

	// QAMonths is the longest gap between QA tests. Source: SourceQA.
	QAMonths int `json:"qaMonths"`
}

// DefaultSettings is a new register's settings.
func DefaultSettings() Settings {
	return Settings{ActAndRules: DefaultActAndRules, Limits: DefaultLimits(), BadgeMonths: 3, QAMonths: 24}
}

// Validate checks settings arriving from the form.
func (s Settings) Validate() error {
	if err := s.Limits.Validate(); err != nil {
		return err
	}
	ok := false
	for _, m := range AllowedBadgeMonths {
		ok = ok || s.BadgeMonths == m
	}
	if !ok {
		return fmt.Errorf("a badge period of %d months does not divide the year evenly: use 1, 2, 3, 4, 6 or 12", s.BadgeMonths)
	}
	if s.QAMonths < 1 || s.QAMonths > 120 {
		return fmt.Errorf("a QA interval of %d months is outside 1 to 120", s.QAMonths)
	}
	if strings.TrimSpace(s.ActAndRules) == "" {
		return errors.New("name the governing Act and rules: leave the default text if unsure")
	}
	return nil
}

// Draft reports whether dose verdicts must be stamped DRAFT.
func (s Settings) Draft() bool { return s.LimitsConfirmedOn.Zero() }
