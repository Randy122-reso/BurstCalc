// Package service mengorkestrasi hitung/render, daftar target dengan cache,
// dan apply/restore dengan token, idempotensi, optimistic concurrency, serta
// verifikasi read-back.
package service

import (
	"errors"
	"fmt"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
)

// ErrUnknownFormat dikembalikan jika format snippet tidak terdaftar.
var ErrUnknownFormat = errors.New("service: format snippet tidak dikenal")

// CalcService menghitung CalcResult dan merender semua snippet dari hasil
// yang sama.
type CalcService struct {
	calculator calc.Calculator
	renderers  []render.Renderer
	byID       map[string]render.Renderer
}

// NewCalcService membuat CalcService dengan semua renderer standar.
func NewCalcService(calculator calc.Calculator) *CalcService {
	renderers := render.AllRenderers()
	byID := make(map[string]render.Renderer, len(renderers))
	for _, r := range renderers {
		byID[r.ID()] = r
	}
	return &CalcService{calculator: calculator, renderers: renderers, byID: byID}
}

// Calculate menghitung CalcInput lalu mengisi SnippetSet dari satu CalcResult.
func (s *CalcService) Calculate(input calc.CalcInput) (calc.CalcResult, error) {
	result, err := s.calculator.Calculate(input)
	if err != nil {
		return calc.CalcResult{}, err
	}
	snippets, err := render.RenderAll(result)
	if err != nil {
		return calc.CalcResult{}, fmt.Errorf("service: render snippet: %w", err)
	}
	result.Snippets = snippets
	return result, nil
}

// Validate menormalkan dan memvalidasi input tanpa merender snippet.
func (s *CalcService) Validate(input calc.CalcInput) (calc.CalcInput, error) {
	normalized, fieldErrs := calc.Prepare(input)
	if len(fieldErrs) > 0 {
		return calc.CalcInput{}, &calc.ValidationError{Errors: fieldErrs}
	}
	return normalized, nil
}

// RenderOne merender satu format snippet dari input yang sudah dihitung ulang
// di server. Format tidak dikenal menghasilkan ErrUnknownFormat.
func (s *CalcService) RenderOne(format string, input calc.CalcInput) (string, error) {
	if _, ok := s.byID[format]; !ok {
		return "", ErrUnknownFormat
	}
	result, err := s.Calculate(input)
	if err != nil {
		return "", err
	}
	return render.RenderByID(format, result)
}

// Formats mengembalikan daftar ID format snippet yang didukung.
func (s *CalcService) Formats() []string {
	ids := make([]string, 0, len(s.renderers))
	for _, r := range s.renderers {
		ids = append(ids, r.ID())
	}
	return ids
}
