package rad

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// VaultKinds are the documents the vault files. The first three are the ones
// the catalog entry names; the rest are for whatever else the RSO keeps.
var VaultKinds = map[string]string{
	"layout-approval": "Layout approval",
	"rso-certificate": "RSO certificate / approval",
	"type-approval":   "Type approval / NOC of the unit",
	"licence":         "e-LORA licence or registration copy",
	"qa-report":       "QA test report",
	"other":           "Other document",
}

// Vault file integrity, worked out by re-hashing the stored file every time
// the register is read.
const (
	IntegrityOK      = "ok"
	IntegrityMissing = "missing"
	IntegrityAltered = "altered"
)

// AllowedExtensions are the file types the vault takes: scans and PDFs.
var AllowedExtensions = map[string]bool{".pdf": true, ".jpg": true, ".jpeg": true, ".png": true}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// VaultDoc is one filed document. The file itself is kept beside the data
// file, named by its SHA-256, and its hash is recorded here so a file that is
// later deleted or changed on disk is reported, not silently trusted.
type VaultDoc struct {
	ID         int       `json:"id"`
	AddedAt    time.Time `json:"addedAt"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	MachineID  int       `json:"machineId"` // 0 = the whole facility
	RefNo      string    `json:"refNo"`
	IssuedOn   Date      `json:"issuedOn"`
	ExpiresOn  Date      `json:"expiresOn"`
	Note       string    `json:"note"`
	SHA256     string    `json:"sha256"`
	Size       int64     `json:"size"`
	Ext        string    `json:"ext"`
	Retired    bool      `json:"retired"`
	RetiredAt  time.Time `json:"retiredAt"`
	RetiredWhy string    `json:"retiredWhy"`
}

// StoredName is the file name inside the vault folder. It carries no personal
// name or number, only the content hash.
func (v VaultDoc) StoredName() string { return v.SHA256 + v.Ext }

// CheckVaultDoc validates a document's details before its file is stored.
func (r *Register) CheckVaultDoc(in *VaultDoc) error {
	in.Title = strings.TrimSpace(in.Title)
	in.RefNo = strings.TrimSpace(in.RefNo)
	in.Note = strings.TrimSpace(in.Note)
	in.Ext = strings.ToLower(in.Ext)
	if _, ok := VaultKinds[in.Kind]; !ok {
		return fmt.Errorf("%q is not a document kind this vault files: choose one from the list", in.Kind)
	}
	if in.Title == "" {
		return errors.New("give the document a title")
	}
	if in.MachineID != 0 {
		if _, ok := r.Machine(in.MachineID); !ok {
			return fmt.Errorf("no machine #%d on the register", in.MachineID)
		}
	}
	if !in.IssuedOn.Zero() && !in.ExpiresOn.Zero() && in.ExpiresOn.Before(in.IssuedOn) {
		return fmt.Errorf("the document expires on %s, before it was issued on %s", in.ExpiresOn, in.IssuedOn)
	}
	if !AllowedExtensions[in.Ext] {
		return fmt.Errorf("the vault takes PDF, JPEG and PNG files, not %q", in.Ext)
	}
	return nil
}

// AddVaultDoc files a document whose bytes are already stored.
func (r *Register) AddVaultDoc(in VaultDoc, now time.Time) (VaultDoc, error) {
	if err := r.CheckVaultDoc(&in); err != nil {
		return VaultDoc{}, err
	}
	if !sha256Hex.MatchString(in.SHA256) || in.Size <= 0 {
		return VaultDoc{}, errors.New("the file was not stored: empty or unreadable")
	}
	in.ID = r.newID()
	in.AddedAt = now.UTC().Truncate(time.Second)
	in.Retired, in.RetiredAt, in.RetiredWhy = false, time.Time{}, ""
	r.Vault = append(r.Vault, in)
	return in, nil
}

// RetireVaultDoc takes a document off the dashboard (a renewed certificate
// replaces it) but keeps the record and the file. Nothing in the vault is
// deleted.
func (r *Register) RetireVaultDoc(id int, why string, now time.Time) error {
	why = strings.TrimSpace(why)
	if why == "" {
		return errors.New("say why the document is retired, e.g. \"replaced by the renewed certificate\"")
	}
	for i, v := range r.Vault {
		if v.ID == id {
			if v.Retired {
				return fmt.Errorf("document #%d is already retired", id)
			}
			r.Vault[i].Retired, r.Vault[i].RetiredAt, r.Vault[i].RetiredWhy = true, now.UTC().Truncate(time.Second), why
			r.logChange(now, "Vault document #%d retired: %s", id, why)
			return nil
		}
	}
	return fmt.Errorf("no vault document #%d", id)
}

// VaultDoc finds a document by id.
func (r *Register) VaultDoc(id int) (VaultDoc, bool) {
	for _, v := range r.Vault {
		if v.ID == id {
			return v, true
		}
	}
	return VaultDoc{}, false
}

// VaultGaps lists, as [subject, message] pairs, the named documents not in the
// vault: a layout approval and a type approval per unit in use, and an RSO
// certificate for the facility. These are prompts, not findings: which
// documents a given unit needs is for the RSO to confirm against AERB.
func (r *Register) VaultGaps() [][2]string {
	have := map[string]bool{}
	for _, v := range r.Vault {
		if !v.Retired {
			have[fmt.Sprintf("%s/%d", v.Kind, v.MachineID)] = true
			have[v.Kind+"/any"] = true
		}
	}
	out := [][2]string{}
	if len(r.Machines) > 0 && !have["rso-certificate/any"] {
		out = append(out, [2]string{"Facility", "No RSO certificate in the vault"})
	}
	for _, m := range r.Machines {
		if m.Retired {
			continue
		}
		for _, k := range []string{"layout-approval", "type-approval"} {
			if !have[fmt.Sprintf("%s/%d", k, m.ID)] {
				out = append(out, [2]string{m.Name(), "No \u201c" + VaultKinds[k] + "\u201d in the vault for this unit (check with your RSO whether it needs one)"})
			}
		}
	}
	return out
}
