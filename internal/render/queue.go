package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
)

// Nama field Simple Queue yang dikelola BurstCalc, dalam urutan kanonik.
const (
	QueueFieldMaxLimit       = "max-limit"
	QueueFieldBurstLimit     = "burst-limit"
	QueueFieldBurstThreshold = "burst-threshold"
	QueueFieldBurstTime      = "burst-time"
	QueueFieldLimitAt        = "limit-at"
	QueueFieldPriority       = "priority"
)

// Nilai default yang dipakai saat record RouterOS tidak memuat field.
const (
	QueueDefaultRate      = "0/0"
	QueueDefaultBurstTime = "0s/0s"
	QueueDefaultPriority  = "8"
	QueueFieldCount       = 6
)

// QueueFieldNames adalah urutan field Simple Queue yang di-set dan di-restore.
var QueueFieldNames = []string{
	QueueFieldMaxLimit,
	QueueFieldBurstLimit,
	QueueFieldBurstThreshold,
	QueueFieldBurstTime,
	QueueFieldLimitAt,
	QueueFieldPriority,
}

// QueueFields adalah enam field Simple Queue yang boleh diubah BurstCalc.
type QueueFields struct {
	MaxLimit       string
	BurstLimit     string
	BurstThreshold string
	BurstTime      string
	LimitAt        string
	Priority       string
}

// QueueValues menurunkan enam field Simple Queue dari CalcResult. Nilai
// memakai format RouterOS: rx/tx adalah upload/download.
func QueueValues(result calc.CalcResult) QueueFields {
	input := result.Input
	return QueueFields{
		MaxLimit:       calc.FormatRatePair(result.Upload.MaxKbps, result.Download.MaxKbps),
		BurstLimit:     calc.FormatRatePair(result.Upload.BurstKbps, result.Download.BurstKbps),
		BurstThreshold: calc.FormatRatePairK(result.Upload.ThresholdKbps, result.Download.ThresholdKbps),
		BurstTime:      fmt.Sprintf("%ds/%ds", input.BurstTimeSec, input.BurstTimeSec),
		LimitAt:        calc.FormatRatePairK(result.Upload.LimitAtKbps, result.Download.LimitAtKbps),
		Priority:       strconv.Itoa(input.Priority),
	}
}

// Pairs mengembalikan pasangan nama-nilai field dalam urutan kanonik.
func (q QueueFields) Pairs() [][2]string {
	return [][2]string{
		{QueueFieldMaxLimit, q.MaxLimit},
		{QueueFieldBurstLimit, q.BurstLimit},
		{QueueFieldBurstThreshold, q.BurstThreshold},
		{QueueFieldBurstTime, q.BurstTime},
		{QueueFieldLimitAt, q.LimitAt},
		{QueueFieldPriority, q.Priority},
	}
}

// String memformat field sebagai satu baris "key=value" yang stabil, dipakai
// untuk Target.CurrentValue, diff UI, dan nilai yang dikembalikan apply.
func (q QueueFields) String() string {
	pairs := q.Pairs()
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p[0]+"="+p[1])
	}
	return strings.Join(parts, " ")
}

// QueueValueFromRecord membentuk nilai kanonik dari record API Simple Queue.
// Field yang tidak ada memakai default RouterOS.
func QueueValueFromRecord(record map[string]string) string {
	get := func(key, fallback string) string {
		v := strings.TrimSpace(record[key])
		if v == "" {
			return fallback
		}
		return v
	}
	q := QueueFields{
		MaxLimit:       get(QueueFieldMaxLimit, QueueDefaultRate),
		BurstLimit:     get(QueueFieldBurstLimit, QueueDefaultRate),
		BurstThreshold: get(QueueFieldBurstThreshold, QueueDefaultRate),
		BurstTime:      get(QueueFieldBurstTime, QueueDefaultBurstTime),
		LimitAt:        get(QueueFieldLimitAt, QueueDefaultRate),
		Priority:       get(QueueFieldPriority, QueueDefaultPriority),
	}
	if normalized, err := NormalizeQueueFields(q); err == nil {
		return normalized.String()
	}
	return q.String()
}

// SimpleQueueRenderer merender perintah update Simple Queue existing.
type SimpleQueueRenderer struct{}

// ID mengembalikan ID format simple-queue.
func (SimpleQueueRenderer) ID() string { return FormatIDSimpleQueue }

// Render menghasilkan snippet /queue simple set dengan 6 field yang
// diizinkan. Field target/name tidak pernah disentuh.
func (SimpleQueueRenderer) Render(result calc.CalcResult) (string, error) {
	return fmt.Sprintf(`/queue simple set [find name="%s"] %s`,
		result.Input.ProfileName, QueueValues(result).String()), nil
}

// ParseQueueValue mem-parse satu baris "key=value ..." menjadi QueueFields
// yang sudah dinormalkan ke format kanonik. Keenam field wajib ada.
func ParseQueueValue(raw string) (QueueFields, error) {
	tokens := strings.Fields(raw)
	values := make(map[string]string, QueueFieldCount)
	for _, tok := range tokens {
		idx := strings.IndexByte(tok, '=')
		if idx <= 0 {
			return QueueFields{}, fmt.Errorf("token queue %q tidak valid", tok)
		}
		key := tok[:idx]
		val := tok[idx+1:]
		if !isQueueFieldName(key) {
			return QueueFields{}, fmt.Errorf("field queue %q tidak dikenal", key)
		}
		if _, dup := values[key]; dup {
			return QueueFields{}, fmt.Errorf("field queue %q duplikat", key)
		}
		if val == "" {
			return QueueFields{}, fmt.Errorf("nilai field queue %q kosong", key)
		}
		values[key] = val
	}
	q := QueueFields{
		MaxLimit:       values[QueueFieldMaxLimit],
		BurstLimit:     values[QueueFieldBurstLimit],
		BurstThreshold: values[QueueFieldBurstThreshold],
		BurstTime:      values[QueueFieldBurstTime],
		LimitAt:        values[QueueFieldLimitAt],
		Priority:       values[QueueFieldPriority],
	}
	return NormalizeQueueFields(q)
}

func isQueueFieldName(name string) bool {
	for _, f := range QueueFieldNames {
		if f == name {
			return true
		}
	}
	return false
}

// NormalizeQueueFields memvalidasi dan menormalkan keenam field queue ke
// format kanonik RouterOS.
func NormalizeQueueFields(q QueueFields) (QueueFields, error) {
	rate := func(field, val string, alwaysK bool) (string, error) {
		rx, tx, err := calc.ParseRatePair(val)
		if err != nil {
			return "", fmt.Errorf("%s: %w", field, err)
		}
		if alwaysK {
			return calc.FormatRatePairK(rx, tx), nil
		}
		return calc.FormatRatePair(rx, tx), nil
	}
	var err error
	out := QueueFields{}
	if out.MaxLimit, err = rate(QueueFieldMaxLimit, q.MaxLimit, false); err != nil {
		return QueueFields{}, err
	}
	if out.BurstLimit, err = rate(QueueFieldBurstLimit, q.BurstLimit, false); err != nil {
		return QueueFields{}, err
	}
	if out.BurstThreshold, err = rate(QueueFieldBurstThreshold, q.BurstThreshold, true); err != nil {
		return QueueFields{}, err
	}
	if out.BurstTime, err = normalizeBurstTimePair(q.BurstTime); err != nil {
		return QueueFields{}, fmt.Errorf("%s: %w", QueueFieldBurstTime, err)
	}
	if out.LimitAt, err = rate(QueueFieldLimitAt, q.LimitAt, true); err != nil {
		return QueueFields{}, err
	}
	if out.Priority, err = normalizePriority(q.Priority); err != nil {
		return QueueFields{}, fmt.Errorf("%s: %w", QueueFieldPriority, err)
	}
	return out, nil
}

// QueueEqual membandingkan dua string queue secara semantik setelah
// dinormalkan (misalnya "8/8" sama dengan "8s/8s" untuk burst-time, dan
// "10000k/20000k" sama dengan "10M/20M").
func QueueEqual(a, b string) bool {
	qa, errA := ParseQueueValue(a)
	qb, errB := ParseQueueValue(b)
	if errA != nil || errB != nil {
		return false
	}
	return qa == qb
}

func normalizePriority(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	parts := strings.Split(raw, "/")
	if len(parts) == 1 {
		// lanjut di bawah
	} else if len(parts) == 2 && strings.TrimSpace(parts[0]) == strings.TrimSpace(parts[1]) {
		raw = strings.TrimSpace(parts[0])
	} else {
		return "", fmt.Errorf("priority %q tidak valid", raw)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < calc.MinPriority || n > calc.MaxPriority {
		return "", fmt.Errorf("priority %q di luar rentang %d..%d", raw, calc.MinPriority, calc.MaxPriority)
	}
	return strconv.Itoa(n), nil
}

func normalizeBurstTimePair(raw string) (string, error) {
	parts := strings.Split(strings.TrimSpace(raw), "/")
	if len(parts) != 2 {
		return "", fmt.Errorf("burst-time %q tidak valid", raw)
	}
	rx, err := parseBurstTimeSide(parts[0])
	if err != nil {
		return "", err
	}
	tx, err := parseBurstTimeSide(parts[1])
	if err != nil {
		return "", err
	}
	return formatBurstTimeSide(rx) + "/" + formatBurstTimeSide(tx), nil
}

// parseBurstTimeSide menerima angka polos (detik) atau durasi Go seperti
// "8s", "500ms", "1m", lalu mengembalikan detik yang dibulatkan ke milidetik.
func parseBurstTimeSide(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("burst-time kosong")
	}
	var seconds float64
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		seconds = v
	} else {
		d, derr := time.ParseDuration(s)
		if derr != nil {
			return 0, fmt.Errorf("burst-time %q tidak valid", raw)
		}
		seconds = d.Seconds()
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0, fmt.Errorf("burst-time %q tidak valid", raw)
	}
	// RouterOS memakai resolusi detik; bulatkan ke milidetik agar stabil.
	seconds = math.Round(seconds*1000) / 1000
	return seconds, nil
}

func formatBurstTimeSide(seconds float64) string {
	if seconds == math.Trunc(seconds) {
		return strconv.FormatInt(int64(seconds), 10) + "s"
	}
	return strconv.FormatFloat(seconds, 'f', -1, 64) + "s"
}
