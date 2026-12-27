package parsers

import (
	"errors"

	apperrors "count_mean/internal/errors"
)

// Error definitions for the parsers package.
// All errors use wrapped static errors as required by err113 linter.
//
// 注意：ErrInsufficientData 為跨套件共用 sentinel —
// 改為 alias 指向 internal/errors 的同名變數，讓 errors.Is(err, parsers.ErrXxx)
// 與 errors.Is(err, apperrors.ErrXxx) 在跨套件呼叫鏈中都能 match。
// 中文訊息由 DataParser 在 return path 內以 fmt.Errorf wrap 提供，避免 sentinel
// 本身改為 wrap 而破壞 errors.Is 非對稱性（cross-package CalculatorError 比對）。
//
//nolint:gochecknoglobals // sentinel error variables
var (
	// ErrInsufficientData 是 apperrors.ErrInsufficientData 的別名。
	ErrInsufficientData = apperrors.ErrInsufficientData
	// ErrNoChannels indicates no valid channels found.
	ErrNoChannels = errors.New("no valid channels found")
	// ErrInconsistentLength indicates data length inconsistency.
	ErrInconsistentLength = errors.New("data length inconsistent")
	// ErrNilData indicates nil data pointer.
	ErrNilData = errors.New("data is nil")
	// ErrTimeSequenceEmpty indicates empty time sequence.
	ErrTimeSequenceEmpty = errors.New("time sequence is empty")
	// ErrTimeNotIncreasing indicates non-increasing sequence.
	ErrTimeNotIncreasing = errors.New("sequence is not increasing")
)
