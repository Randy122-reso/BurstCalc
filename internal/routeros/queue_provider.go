package routeros

import (
	"context"
	"strings"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
)

const simpleQueuePath = "/queue/simple"

// SimpleQueueProvider mengelola enam field burst pada /queue/simple existing.
// Field name, target, parent, dan field lain tidak pernah disentuh.
type SimpleQueueProvider struct {
	client  RouterClient
	backoff time.Duration
}

var _ RouterProvider = (*SimpleQueueProvider)(nil)

// NewSimpleQueueProvider membuat provider Simple Queue.
func NewSimpleQueueProvider(client RouterClient) *SimpleQueueProvider {
	return &SimpleQueueProvider{client: client, backoff: DefaultRetryBackoff}
}

// Kind mengembalikan "queue".
func (p *SimpleQueueProvider) Kind() string { return "queue" }

// List membaca Simple Queue non-dinamis. Target dynamic tidak dimasukkan.
func (p *SimpleQueueProvider) List(ctx context.Context) ([]Target, error) {
	records, err := p.client.Call(ctx, []string{simpleQueuePath + "/print"})
	if err != nil {
		return nil, err
	}
	targets := make([]Target, 0, len(records))
	for _, rec := range records {
		if rec["dynamic"] == "true" {
			continue
		}
		targets = append(targets, Target{
			ID:           rec["id"],
			Kind:         "queue",
			Name:         rec["name"],
			CurrentValue: render.QueueValueFromRecord(rec),
			Disabled:     rec["disabled"] == "true",
			Dynamic:      false,
		})
	}
	sortTargets(targets)
	return targets, nil
}

// Apply meng-update enam field burst Simple Queue dan memverifikasi read-back.
func (p *SimpleQueueProvider) Apply(ctx context.Context, target Target, result calc.CalcResult) (string, error) {
	return p.setAndVerify(ctx, target, render.QueueValues(result))
}

// Restore mengembalikan enam field Simple Queue ke nilai sebelumnya.
func (p *SimpleQueueProvider) Restore(ctx context.Context, target Target, previousValue string) (string, error) {
	fields, err := render.ParseQueueValue(previousValue)
	if err != nil {
		return "", &InvalidValueError{Field: "previousValue", Message: "nilai queue sebelumnya tidak valid: " + err.Error()}
	}
	return p.setAndVerify(ctx, target, fields)
}

func (p *SimpleQueueProvider) setAndVerify(ctx context.Context, target Target, fields render.QueueFields) (string, error) {
	// Pastikan semua nilai aman sebelum menyentuh RouterOS.
	for _, pair := range fields.Pairs() {
		if pair[1] == "" || strings.ContainsAny(pair[1], " \t\r\n\x00") {
			return "", &InvalidValueError{Field: pair[0], Message: "nilai field queue tidak valid"}
		}
	}
	if target.ID == "" {
		return "", &TargetNotFoundError{Kind: "queue", ID: target.ID, Name: target.Name}
	}

	records, err := p.client.Call(ctx, []string{simpleQueuePath + "/print"})
	if err != nil {
		return "", err
	}
	rec := findRecord(records, target.ID)
	if rec == nil {
		return "", &TargetNotFoundError{Kind: "queue", ID: target.ID, Name: target.Name}
	}
	if rec["name"] != target.Name {
		return "", &TargetMismatchError{Kind: "queue", ID: target.ID, ExpectedName: target.Name, ActualName: rec["name"]}
	}
	if rec["dynamic"] == "true" {
		return "", &DynamicTargetError{Kind: "queue", Name: target.Name}
	}
	current := render.QueueValueFromRecord(rec)
	if !render.QueueEqual(current, target.CurrentValue) {
		return "", &StaleTargetError{Kind: "queue", Name: target.Name, ExpectedValue: target.CurrentValue, CurrentValue: current}
	}

	// Hanya .id dan enam field yang diizinkan yang dikirim ke /queue/simple/set.
	setWords := make([]string, 0, 8)
	setWords = append(setWords, simpleQueuePath+"/set", "=.id="+target.ID)
	for _, pair := range fields.Pairs() {
		setWords = append(setWords, "="+pair[0]+"="+pair[1])
	}
	_, setErr := p.client.Call(ctx, setWords)
	if setErr != nil && !IsTimeout(setErr) {
		return "", setErr
	}

	newValue := fields.String()
	verified, actual, rbErr := readBackWithRetry(ctx, p.client, simpleQueuePath, target, p.backoff, func(rec map[string]string) (bool, string) {
		cur := render.QueueValueFromRecord(rec)
		return render.QueueEqual(cur, newValue), cur
	})
	if verified {
		return newValue, nil
	}
	if rbErr != nil {
		if setErr != nil {
			return "", &VerifyError{Kind: "queue", Name: target.Name, ExpectedValue: newValue, SetTimedOut: true, Cause: rbErr}
		}
		return "", rbErr
	}
	return "", &VerifyError{
		Kind:          "queue",
		Name:          target.Name,
		ExpectedValue: newValue,
		ActualValue:   actual,
		SetTimedOut:   setErr != nil,
	}
}
