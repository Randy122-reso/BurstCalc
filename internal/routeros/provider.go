package routeros

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
)

// DefaultRetryBackoff adalah jeda retry list/read-back sesuai kontrak (250 ms).
const DefaultRetryBackoff = 250 * time.Millisecond

// Target adalah objek RouterOS existing yang bisa di-update lewat apply.
type Target struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"` // ppp, hotspot, queue
	Name         string `json:"name"`
	CurrentValue string `json:"currentValue"`
	Disabled     bool   `json:"disabled"`
	Dynamic      bool   `json:"dynamic"`
}

// RouterProvider adalah kontrak provider apply per jenis objek RouterOS.
// Implementasi tidak pernah membuat atau menghapus objek.
type RouterProvider interface {
	Kind() string
	List(ctx context.Context) ([]Target, error)
	Apply(ctx context.Context, target Target, result calc.CalcResult) (string, error)
	Restore(ctx context.Context, target Target, previousValue string) (string, error)
}

// RouterClient adalah kontrak koneksi API RouterOS.
type RouterClient interface {
	Call(ctx context.Context, words []string) ([]map[string]string, error)
}

// TargetNotFoundError: target dengan .id tertentu tidak ada di RouterOS.
type TargetNotFoundError struct {
	Kind string
	ID   string
	Name string
}

func (e *TargetNotFoundError) Error() string {
	return fmt.Sprintf("target %s %q (id %s) tidak ditemukan di RouterOS", e.Kind, e.Name, e.ID)
}

// TargetMismatchError: .id ditemukan tetapi namanya berbeda dari yang diharapkan.
type TargetMismatchError struct {
	Kind         string
	ID           string
	ExpectedName string
	ActualName   string
}

func (e *TargetMismatchError) Error() string {
	return fmt.Sprintf("target %s id %s bernama %q, bukan %q", e.Kind, e.ID, e.ActualName, e.ExpectedName)
}

// StaleTargetError: nilai di RouterOS sudah berbeda dari nilai lama yang
// diharapkan (optimistic concurrency).
type StaleTargetError struct {
	Kind          string
	Name          string
	ExpectedValue string
	CurrentValue  string
}

func (e *StaleTargetError) Error() string {
	return fmt.Sprintf("nilai target %s %q sudah berubah di RouterOS", e.Kind, e.Name)
}

// DynamicTargetError: target dynamic tidak boleh diubah.
type DynamicTargetError struct {
	Kind string
	Name string
}

func (e *DynamicTargetError) Error() string {
	return fmt.Sprintf("target %s %q bersifat dynamic dan tidak boleh diubah", e.Kind, e.Name)
}

// VerifyError: read-back tidak membuktikan nilai baru terpasang.
type VerifyError struct {
	Kind          string
	Name          string
	ExpectedValue string
	ActualValue   string
	SetTimedOut   bool
	Cause         error
}

func (e *VerifyError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("verifikasi read-back target %s %q gagal: %v", e.Kind, e.Name, e.Cause)
	}
	return fmt.Sprintf("read-back target %s %q tidak cocok: dapat %q, harap %q", e.Kind, e.Name, e.ActualValue, e.ExpectedValue)
}

// Unwrap mengembalikan error penyebab bila ada.
func (e *VerifyError) Unwrap() error { return e.Cause }

// InvalidValueError: nilai yang akan di-set tidak valid.
type InvalidValueError struct {
	Field   string
	Message string
}

func (e *InvalidValueError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func findRecord(records []map[string]string, id string) map[string]string {
	for _, rec := range records {
		if rec["id"] == id {
			return rec
		}
	}
	return nil
}

func sortTargets(targets []Target) {
	sort.SliceStable(targets, func(i, j int) bool {
		a, b := strings.ToLower(targets[i].Name), strings.ToLower(targets[j].Name)
		if a == b {
			return targets[i].ID < targets[j].ID
		}
		// Target tanpa nama diletakkan di akhir.
		if a == "" {
			return false
		}
		if b == "" {
			return true
		}
		return a < b
	})
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return &Error{Kind: KindTimeout, Message: "timeout", Err: ctx.Err()}
	case <-t.C:
		return nil
	}
}

// readBackWithRetry membaca ulang target maksimum 2 kali (1 retry dengan
// backoff). check menerima record target dan mengembalikan (cocok, nilai aktual).
func readBackWithRetry(
	ctx context.Context,
	client RouterClient,
	path string,
	target Target,
	backoff time.Duration,
	check func(rec map[string]string) (bool, string),
) (verified bool, actual string, err error) {
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			if sleepErr := sleepContext(ctx, backoff); sleepErr != nil {
				return false, actual, sleepErr
			}
		}
		records, callErr := client.Call(ctx, []string{path + "/print"})
		if callErr != nil {
			err = callErr
			if attempt == 0 {
				continue
			}
			return false, actual, err
		}
		err = nil
		rec := findRecord(records, target.ID)
		if rec == nil || rec["name"] != target.Name {
			verified, actual = false, ""
			if attempt == 0 {
				continue
			}
			return false, actual, nil
		}
		ok, val := check(rec)
		verified, actual = ok, val
		if ok {
			return true, actual, nil
		}
	}
	return verified, actual, nil
}

// rateLimitProvider adalah implementasi bersama untuk PPP profile dan
// Hotspot user profile: keduanya hanya memiliki field rate-limit.
type rateLimitProvider struct {
	kind    string
	path    string
	client  RouterClient
	backoff time.Duration
}

func (p *rateLimitProvider) list(ctx context.Context) ([]Target, error) {
	records, err := p.client.Call(ctx, []string{p.path + "/print"})
	if err != nil {
		return nil, err
	}
	targets := make([]Target, 0, len(records))
	for _, rec := range records {
		targets = append(targets, Target{
			ID:           rec["id"],
			Kind:         p.kind,
			Name:         rec["name"],
			CurrentValue: rec["rate-limit"],
			Disabled:     rec["disabled"] == "true",
			Dynamic:      rec["dynamic"] == "true",
		})
	}
	sortTargets(targets)
	return targets, nil
}

// setAndVerify hanya mengirim sentence set berisi .id dan field rate-limit.
func (p *rateLimitProvider) setAndVerify(ctx context.Context, target Target, newValue string) (string, error) {
	if err := validateRateLimitValue("rate-limit", newValue); err != nil {
		return "", err
	}
	if target.ID == "" {
		return "", &TargetNotFoundError{Kind: p.kind, ID: target.ID, Name: target.Name}
	}

	records, err := p.client.Call(ctx, []string{p.path + "/print"})
	if err != nil {
		return "", err
	}
	rec := findRecord(records, target.ID)
	if rec == nil {
		return "", &TargetNotFoundError{Kind: p.kind, ID: target.ID, Name: target.Name}
	}
	if rec["name"] != target.Name {
		return "", &TargetMismatchError{Kind: p.kind, ID: target.ID, ExpectedName: target.Name, ActualName: rec["name"]}
	}
	if rec["dynamic"] == "true" {
		return "", &DynamicTargetError{Kind: p.kind, Name: target.Name}
	}
	if current := rec["rate-limit"]; current != target.CurrentValue {
		return "", &StaleTargetError{Kind: p.kind, Name: target.Name, ExpectedValue: target.CurrentValue, CurrentValue: current}
	}

	setWords := []string{p.path + "/set", "=.id=" + target.ID, "=rate-limit=" + newValue}
	_, setErr := p.client.Call(ctx, setWords)
	if setErr != nil && !IsTimeout(setErr) {
		return "", setErr
	}

	verified, actual, rbErr := readBackWithRetry(ctx, p.client, p.path, target, p.backoff, func(rec map[string]string) (bool, string) {
		v := rec["rate-limit"]
		return v == newValue, v
	})
	if verified {
		return newValue, nil
	}
	// Set timeout bersifat ambigu: status hanya sukses jika read-back
	// membuktikan nilai baru sudah terpasang.
	if rbErr != nil {
		if setErr != nil {
			return "", &VerifyError{Kind: p.kind, Name: target.Name, ExpectedValue: newValue, SetTimedOut: true, Cause: rbErr}
		}
		return "", rbErr
	}
	return "", &VerifyError{
		Kind:          p.kind,
		Name:          target.Name,
		ExpectedValue: newValue,
		ActualValue:   actual,
		SetTimedOut:   setErr != nil,
	}
}

func (p *rateLimitProvider) restore(ctx context.Context, target Target, previousValue string) (string, error) {
	if err := validateRateLimitValue("previousValue", previousValue); err != nil {
		return "", err
	}
	return p.setAndVerify(ctx, target, previousValue)
}

// validateRateLimitValue memastikan nilai rate-limit/properti restore hanya
// berisi ASCII printable (tanpa newline, NUL, atau karakter kontrol) dan
// panjangnya wajar. String kosong diizinkan untuk mengosongkan rate-limit.
func validateRateLimitValue(field, value string) error {
	if len(value) > 512 {
		return &InvalidValueError{Field: field, Message: "panjang nilai melebihi 512 karakter"}
	}
	for i := 0; i < len(value); i++ {
		b := value[i]
		if b < 0x20 || b >= 0x7f {
			return &InvalidValueError{Field: field, Message: "nilai memuat karakter kontrol atau non-ASCII"}
		}
	}
	return nil
}
