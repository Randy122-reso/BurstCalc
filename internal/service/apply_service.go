package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/routeros"
)

const (
	defaultIdemTTL         = 600 * time.Second
	defaultIdemMaxEntries  = 128
	defaultApplyQueueWait  = 2 * time.Second
	defaultCleanupInterval = 60 * time.Second
	maxRequestValueLength  = 1024
	maxTargetIDLength      = 64
	maxTargetNameLength    = 64
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// OpError adalah error operasi service yang sudah dipetakan ke status HTTP
// dan kode error API yang konsisten.
type OpError struct {
	Status  int
	Code    string
	Message string
	Details any
	Err     error
}

func (e *OpError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return e.Code + ": " + e.Message
}

// Unwrap mengembalikan error penyebab.
func (e *OpError) Unwrap() error { return e.Err }

// ApplyRequest adalah payload apply ke target existing.
type ApplyRequest struct {
	ClientRequestID string         `json:"clientRequestId"`
	TargetID        string         `json:"targetId"`
	TargetName      string         `json:"targetName"`
	ExpectedValue   string         `json:"expectedValue"`
	Input           calc.CalcInput `json:"input"`
}

// RestoreRequest adalah payload restore nilai sebelumnya.
type RestoreRequest struct {
	ClientRequestID string `json:"clientRequestId"`
	TargetKind      string `json:"targetKind"`
	TargetID        string `json:"targetId"`
	TargetName      string `json:"targetName"`
	ExpectedValue   string `json:"expectedValue"`
	PreviousValue   string `json:"previousValue"`
}

// ApplyResponse adalah hasil apply atau restore yang sukses terverifikasi.
type ApplyResponse struct {
	Status        string           `json:"status"` // applied atau restored
	TargetKind    string           `json:"targetKind"`
	TargetID      string           `json:"targetId"`
	TargetName    string           `json:"targetName"`
	PreviousValue string           `json:"previousValue"`
	AppliedValue  string           `json:"appliedValue"`
	Verified      bool             `json:"verified"`
	Replayed      bool             `json:"replayed,omitempty"`
	Result        *calc.CalcResult `json:"result,omitempty"`
}

type idemEntry struct {
	hash      string
	response  ApplyResponse
	createdAt time.Time
	expiresAt time.Time
	seq       uint64
}

// ApplyService mengatur token admin, idempotensi clientRequestId, batas satu
// apply bersamaan, optimistik konkurensi lewat provider, dan verifikasi
// read-back.
type ApplyService struct {
	calc       *CalcService
	providers  map[string]routeros.RouterProvider
	tokenHash  []byte
	now        func() time.Time
	idemTTL    time.Duration
	idemMax    int
	applyWait  time.Duration
	cleanupInt time.Duration
	sem        chan struct{}

	mu          sync.Mutex
	idem        map[string]idemEntry
	lastCleanup time.Time
	seq         uint64
}

// NewApplyService membuat ApplyService. adminTokenSHA256 harus 64 karakter hex.
func NewApplyService(calcSvc *CalcService, providers []routeros.RouterProvider, adminTokenSHA256 string) (*ApplyService, error) {
	hash, err := hex.DecodeString(strings.TrimSpace(adminTokenSHA256))
	if err != nil || len(hash) != sha256.Size {
		return nil, errors.New("service: ADMIN_TOKEN_SHA256 harus 64 karakter hex")
	}
	byKind := make(map[string]routeros.RouterProvider, len(providers))
	for _, p := range providers {
		byKind[p.Kind()] = p
	}
	now := time.Now
	return &ApplyService{
		calc:        calcSvc,
		providers:   byKind,
		tokenHash:   hash,
		now:         now,
		idemTTL:     defaultIdemTTL,
		idemMax:     defaultIdemMaxEntries,
		applyWait:   defaultApplyQueueWait,
		cleanupInt:  defaultCleanupInterval,
		sem:         make(chan struct{}, 1),
		idem:        make(map[string]idemEntry),
		lastCleanup: now(),
	}, nil
}

// VerifyToken membandingkan SHA-256 token dengan hash tersimpan secara
// constant-time. Token asli tidak pernah disimpan.
func (s *ApplyService) VerifyToken(token string) bool {
	if token == "" || len(token) > 1024 {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], s.tokenHash) == 1
}

// Apply menghitung ulang input di server lalu meng-update target existing
// lewat provider, dengan idempotensi dan verifikasi read-back.
func (s *ApplyService) Apply(ctx context.Context, kind string, req ApplyRequest) (*ApplyResponse, error) {
	provider, ok := s.providers[kind]
	if !ok {
		return nil, &OpError{Status: 404, Code: "unknown_target_kind", Message: "Jenis target tidak dikenal."}
	}

	payloadHash, err := hashPayload("apply", kind, req)
	if err != nil {
		return nil, &OpError{Status: 500, Code: "internal_error", Message: "Terjadi kesalahan internal.", Err: err}
	}
	// Idempotensi diperiksa sebelum validasi agar clientRequestId yang sama
	// dengan payload berbeda selalu ditolak 409, bukan 422.
	if cached, ok, err := s.lookupIdempotent(req.ClientRequestID, payloadHash); err != nil {
		return nil, err
	} else if ok {
		return cached, nil
	}

	fieldErrs := validateCommonFields(req.ClientRequestID, req.TargetID, req.TargetName, req.ExpectedValue)
	result, err := s.calc.Calculate(req.Input)
	if err != nil {
		var ve *calc.ValidationError
		if errors.As(err, &ve) {
			fieldErrs = append(fieldErrs, ve.Errors...)
		} else {
			return nil, &OpError{Status: 500, Code: "internal_error", Message: "Terjadi kesalahan internal.", Err: err}
		}
	}
	if len(fieldErrs) > 0 {
		return nil, &OpError{Status: 422, Code: "validation_failed", Message: "Request apply tidak valid.", Details: fieldErrs}
	}

	release, err := s.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	// Periksa ulang setelah mendapat giliran: request kembar yang menunggu
	// bisa saja sudah selesai dan tersimpan di cache.
	if cached, ok, err := s.lookupIdempotent(req.ClientRequestID, payloadHash); err != nil {
		return nil, err
	} else if ok {
		return cached, nil
	}

	target := routeros.Target{
		ID:           req.TargetID,
		Kind:         kind,
		Name:         req.TargetName,
		CurrentValue: req.ExpectedValue,
	}
	verified, err := provider.Apply(ctx, target, result)
	if err != nil {
		return nil, MapRouterError(err)
	}
	resp := ApplyResponse{
		Status:        "applied",
		TargetKind:    kind,
		TargetID:      req.TargetID,
		TargetName:    req.TargetName,
		PreviousValue: req.ExpectedValue,
		AppliedValue:  verified,
		Verified:      true,
		Result:        &result,
	}
	s.storeIdempotent(req.ClientRequestID, payloadHash, resp)
	return &resp, nil
}

// Restore mengembalikan target ke nilai sebelumnya dengan optimistic
// concurrency terhadap nilai yang sedang berlaku (ExpectedValue).
func (s *ApplyService) Restore(ctx context.Context, req RestoreRequest) (*ApplyResponse, error) {
	provider, ok := s.providers[req.TargetKind]
	if !ok {
		return nil, &OpError{
			Status:  422,
			Code:    "validation_failed",
			Message: "Request restore tidak valid.",
			Details: []calc.FieldError{{Field: "targetKind", Message: "harus salah satu dari ppp, hotspot, atau queue"}},
		}
	}

	payloadHash, err := hashPayload("restore", req.TargetKind, req)
	if err != nil {
		return nil, &OpError{Status: 500, Code: "internal_error", Message: "Terjadi kesalahan internal.", Err: err}
	}
	if cached, ok, err := s.lookupIdempotent(req.ClientRequestID, payloadHash); err != nil {
		return nil, err
	} else if ok {
		return cached, nil
	}

	fieldErrs := validateCommonFields(req.ClientRequestID, req.TargetID, req.TargetName, req.ExpectedValue)
	if msg := validatePrintableValue("previousValue", req.PreviousValue, maxRequestValueLength); msg != "" {
		fieldErrs = append(fieldErrs, calc.FieldError{Field: "previousValue", Message: msg})
	}
	if len(fieldErrs) > 0 {
		return nil, &OpError{Status: 422, Code: "validation_failed", Message: "Request restore tidak valid.", Details: fieldErrs}
	}

	release, err := s.acquireSlot(ctx)
	if err != nil {
		return nil, err
	}
	defer release()

	if cached, ok, err := s.lookupIdempotent(req.ClientRequestID, payloadHash); err != nil {
		return nil, err
	} else if ok {
		return cached, nil
	}

	target := routeros.Target{
		ID:           req.TargetID,
		Kind:         req.TargetKind,
		Name:         req.TargetName,
		CurrentValue: req.ExpectedValue,
	}
	verified, err := provider.Restore(ctx, target, req.PreviousValue)
	if err != nil {
		return nil, MapRouterError(err)
	}
	resp := ApplyResponse{
		Status:        "restored",
		TargetKind:    req.TargetKind,
		TargetID:      req.TargetID,
		TargetName:    req.TargetName,
		PreviousValue: req.ExpectedValue,
		AppliedValue:  verified,
		Verified:      true,
	}
	s.storeIdempotent(req.ClientRequestID, payloadHash, resp)
	return &resp, nil
}

func (s *ApplyService) acquireSlot(ctx context.Context) (func(), error) {
	select {
	case s.sem <- struct{}{}:
		return func() { <-s.sem }, nil
	default:
	}
	timer := time.NewTimer(s.applyWait)
	defer timer.Stop()
	select {
	case s.sem <- struct{}{}:
		return func() { <-s.sem }, nil
	case <-timer.C:
		return nil, &OpError{Status: 429, Code: "apply_busy", Message: "Apply lain sedang berjalan; coba lagi sebentar."}
	case <-ctx.Done():
		return nil, &OpError{Status: 504, Code: "routeros_timeout", Message: "Permintaan apply dibatalkan sebelum mendapat giliran.", Err: ctx.Err()}
	}
}

func (s *ApplyService) lookupIdempotent(key, hash string) (*ApplyResponse, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupLocked(now)
	entry, ok := s.idem[key]
	if !ok {
		return nil, false, nil
	}
	if !now.Before(entry.expiresAt) {
		delete(s.idem, key)
		return nil, false, nil
	}
	if entry.hash != hash {
		return nil, false, &OpError{
			Status:  409,
			Code:    "idempotency_conflict",
			Message: "clientRequestId sudah dipakai untuk payload yang berbeda.",
		}
	}
	resp := entry.response
	resp.Replayed = true
	return &resp, true, nil
}

func (s *ApplyService) storeIdempotent(key, hash string, resp ApplyResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.cleanupLocked(now)
	if _, exists := s.idem[key]; !exists && len(s.idem) >= s.idemMax {
		// Eviksi entri yang paling lama dibuat (urutan seq deterministik).
		var oldestKey string
		var oldestSeq uint64
		for k, e := range s.idem {
			if oldestKey == "" || e.seq < oldestSeq {
				oldestKey, oldestSeq = k, e.seq
			}
		}
		if oldestKey != "" {
			delete(s.idem, oldestKey)
		}
	}
	s.seq++
	resp.Replayed = false
	s.idem[key] = idemEntry{hash: hash, response: resp, createdAt: now, expiresAt: now.Add(s.idemTTL), seq: s.seq}
}

// cleanupLocked menghapus entri idempotensi kedaluwarsa paling cepat setiap
// 60 detik (lazy, tanpa goroutine polling).
func (s *ApplyService) cleanupLocked(now time.Time) {
	if now.Sub(s.lastCleanup) < s.cleanupInt {
		return
	}
	for k, e := range s.idem {
		if !now.Before(e.expiresAt) {
			delete(s.idem, k)
		}
	}
	s.lastCleanup = now
}

func hashPayload(prefix, discriminator string, payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(prefix))
	h.Write([]byte{0})
	h.Write([]byte(discriminator))
	h.Write([]byte{0})
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validateCommonFields(clientRequestID, targetID, targetName, expectedValue string) []calc.FieldError {
	var errs []calc.FieldError
	add := func(field, msg string) {
		errs = append(errs, calc.FieldError{Field: field, Message: msg})
	}
	if !uuidPattern.MatchString(clientRequestID) {
		add("clientRequestId", "harus UUID yang valid")
	}
	if targetID == "" || len(targetID) > maxTargetIDLength || !isPrintableASCII(targetID, false) {
		add("targetId", "wajib diisi, maksimum 64 karakter ASCII tanpa spasi atau karakter kontrol")
	}
	if targetName == "" || len(targetName) > maxTargetNameLength || !isPrintableASCII(targetName, true) {
		add("targetName", "wajib diisi, maksimum 64 karakter ASCII tanpa karakter kontrol")
	}
	if msg := validatePrintableValue("expectedValue", expectedValue, maxRequestValueLength); msg != "" {
		add("expectedValue", msg)
	}
	return errs
}

func validatePrintableValue(_ string, value string, maxLen int) string {
	if len(value) > maxLen {
		return fmt.Sprintf("maksimum %d karakter", maxLen)
	}
	if !isPrintableASCII(value, true) {
		return "hanya boleh karakter ASCII printable"
	}
	return ""
}

func isPrintableASCII(s string, allowSpace bool) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b >= 0x7f {
			return false
		}
		if b == ' ' && !allowSpace {
			return false
		}
	}
	return true
}

// MapRouterError memetakan error provider/routeros ke OpError dengan status
// HTTP dan kode error yang konsisten. Error yang sudah berupa *OpError
// dikembalikan apa adanya.
func MapRouterError(err error) *OpError {
	var op *OpError
	if errors.As(err, &op) {
		return op
	}
	var nf *routeros.TargetNotFoundError
	if errors.As(err, &nf) {
		return &OpError{Status: 404, Code: "target_not_found", Message: "Target tidak ditemukan di RouterOS; tidak ada objek yang dibuat.", Err: err}
	}
	var mm *routeros.TargetMismatchError
	if errors.As(err, &mm) {
		return &OpError{Status: 409, Code: "target_mismatch", Message: "Nama target tidak cocok dengan .id di RouterOS; muat ulang daftar target.", Err: err}
	}
	var stale *routeros.StaleTargetError
	if errors.As(err, &stale) {
		return &OpError{
			Status:  409,
			Code:    "stale_target",
			Message: "Nilai target di RouterOS sudah berubah; muat ulang daftar target.",
			Details: map[string]any{"currentValue": stale.CurrentValue},
			Err:     err,
		}
	}
	var dyn *routeros.DynamicTargetError
	if errors.As(err, &dyn) {
		return &OpError{Status: 409, Code: "target_dynamic", Message: "Target dynamic tidak boleh diubah.", Err: err}
	}
	var ive *routeros.InvalidValueError
	if errors.As(err, &ive) {
		if ive.Field == "previousValue" {
			return &OpError{
				Status:  422,
				Code:    "invalid_previous_value",
				Message: "Nilai sebelumnya tidak valid: " + ive.Message,
				Details: []calc.FieldError{{Field: "previousValue", Message: ive.Message}},
				Err:     err,
			}
		}
		return &OpError{
			Status:  422,
			Code:    "invalid_value",
			Message: "Nilai yang akan di-set tidak valid.",
			Details: []calc.FieldError{{Field: ive.Field, Message: ive.Message}},
			Err:     err,
		}
	}
	var vf *routeros.VerifyError
	if errors.As(err, &vf) {
		message := "Read-back tidak cocok dengan nilai yang di-set."
		if vf.SetTimedOut && vf.Cause != nil {
			message = "Set ke RouterOS timeout dan read-back gagal memverifikasi nilai baru."
		} else if vf.SetTimedOut {
			message = "Set ke RouterOS timeout; read-back menunjukkan nilai baru belum terpasang."
		}
		details := map[string]any{
			"expectedValue": vf.ExpectedValue,
			"actualValue":   vf.ActualValue,
			"setTimedOut":   vf.SetTimedOut,
		}
		if vf.Cause != nil {
			details["readBackError"] = routerErrorMessage(vf.Cause)
		}
		return &OpError{Status: 502, Code: "verify_failed", Message: message, Details: details, Err: err}
	}
	var re *routeros.Error
	if errors.As(err, &re) {
		switch re.Kind {
		case routeros.KindTimeout:
			return &OpError{Status: 504, Code: "routeros_timeout", Message: "RouterOS API timeout.", Err: err}
		case routeros.KindAuth:
			return &OpError{Status: 502, Code: "routeros_auth_failed", Message: "Autentikasi RouterOS API gagal.", Err: err}
		case routeros.KindTLSPin:
			return &OpError{Status: 502, Code: "routeros_tls_pin_mismatch", Message: "Fingerprint certificate RouterOS API tidak cocok dengan pin.", Err: err}
		case routeros.KindUnavailable:
			return &OpError{Status: 502, Code: "routeros_unavailable", Message: "RouterOS API tidak terjangkau.", Err: err}
		case routeros.KindAPI:
			return &OpError{Status: 502, Code: "routeros_error", Message: "RouterOS API menolak perintah.", Err: err}
		case routeros.KindProtocol:
			return &OpError{Status: 502, Code: "routeros_protocol_error", Message: "Balasan RouterOS API tidak valid.", Err: err}
		}
		return &OpError{Status: 502, Code: "routeros_error", Message: "RouterOS API mengembalikan error.", Err: err}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &OpError{Status: 504, Code: "routeros_timeout", Message: "RouterOS API timeout.", Err: err}
	}
	return &OpError{Status: 500, Code: "internal_error", Message: "Terjadi kesalahan internal.", Err: err}
}
