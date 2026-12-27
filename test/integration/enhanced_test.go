package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"count_mean/internal/calculator"
	"count_mean/internal/config"
	"count_mean/internal/i18n"
	"count_mean/internal/io"
	"count_mean/internal/logging"
	"count_mean/internal/security"
	"count_mean/internal/security/fsperm"
	"count_mean/internal/validation/filename"
)

// TestIntegrationFullWorkflow tests the complete workflow of the application.
func TestIntegrationFullWorkflow(t *testing.T) {
	// Setup test directories
	tempDir := t.TempDir()
	inputDir := filepath.Join(tempDir, "input")
	outputDir := filepath.Join(tempDir, "output")
	operateDir := filepath.Join(tempDir, "operate")

	require.NoError(t, os.MkdirAll(inputDir, fsperm.DirPerm))
	require.NoError(t, os.MkdirAll(outputDir, fsperm.DirPerm))
	require.NoError(t, os.MkdirAll(operateDir, fsperm.DirPerm))

	// Create test config
	cfg := &config.AppConfig{
		ScalingFactor: 10,
		PhaseLabels:   []string{"Phase1", "Phase2", "Phase3"},
		Precision:     2,
		OutputFormat:  "csv",
		BOMEnabled:    false,
		InputDir:      inputDir,
		OutputDir:     outputDir,
		OperateDir:    operateDir,
		Language:      "zh-TW",
	}

	// Initialize logging for tests
	err := logging.InitLogger(logging.LevelDebug, tempDir, false)
	require.NoError(t, err)
	// Windows 不能刪除仍開著的檔案:TempDir 清理前先釋放 app.log。
	t.Cleanup(func() { _ = logging.ShutdownLogger() })

	t.Run("CompleteEMGDataProcessing", func(t *testing.T) {
		// Create test CSV data
		testData := [][]string{
			{"Time", "EMG_Channel1", "EMG_Channel2"},
			{"0.1", "100.5", "50.2"},
			{"0.2", "120.3", "55.1"},
			{"0.3", "110.8", "52.3"},
			{"0.4", "130.2", "58.7"},
			{"0.5", "125.6", "56.9"},
		}

		// Create CSV handler and write test file(File-based writer 落在 OutputDir)
		csvHandler := io.NewCSVHandler(cfg)
		testFilePath, err := csvHandler.WriteFileCSV(io.WriteRequest{Filename: "test_emg.csv"}, testData)
		require.NoError(t, err)

		// Test reading the file back
		records, err := csvHandler.ReadCSV(testFilePath)
		require.NoError(t, err)
		assert.Equal(t, len(testData), len(records))
		assert.Equal(t, testData[0], records[0])

		// Test calculator
		calculator := calculator.NewMaxMeanCalculator(cfg.ScalingFactor)
		results, err := calculator.CalculateFromRawData(context.Background(), records, 2)
		require.NoError(t, err)
		assert.Len(t, results, 2) // Two channels

		// Verify results structure
		for i, result := range results {
			assert.Equal(t, i+1, result.ColumnIndex)
			assert.Greater(t, result.MaxMean, 0.0)
			assert.Greater(t, result.EndTime, result.StartTime)
		}

		// Test output generation via format-aware write (WriteMaxMean 透過 cfg.OutputDir 解析)
		_, err = csvHandler.WriteMaxMean(
			io.WriteRequest{Filename: "test_results.csv"},
			records[0], results, 0.1, 0.5,
		)
		require.NoError(t, err)

		// Verify output file exists and is readable
		outputPath := filepath.Join(outputDir, "test_results.csv")
		_, err = csvHandler.ReadCSV(outputPath)
		require.NoError(t, err)
	})

	t.Run("SecurityAndValidationIntegration", func(t *testing.T) {
		validator := filename.NewValidator()
		// ValidateFilePath(allow-list)已刪(ADR-0055,修訂 ADR-0038 §3.2);
		// 使用者選的檔案走 ValidateExternalPath:traversal / 敏感位置,不限 allow-list。
		pathValidator := security.DefaultValidator()

		// Test path validation integration
		validPath := filepath.Join(inputDir, "valid.csv")
		err := pathValidator.ValidateExternalPath(validPath)
		assert.NoError(t, err)

		// Test invalid path
		invalidPath := "../../../etc/passwd"
		err = pathValidator.ValidateExternalPath(invalidPath)
		assert.Error(t, err)

		// Test filename validation
		err = validator.ValidateFilename("valid.csv")
		assert.NoError(t, err)

		err = validator.ValidateFilename("invalid\x00.csv")
		assert.Error(t, err)
	})

	t.Run("ErrorHandlingIntegration", func(t *testing.T) {
		csvHandler := io.NewCSVHandler(cfg)

		// Test reading non-existent file
		_, err := csvHandler.ReadCSV(filepath.Join(inputDir, "nonexistent.csv"))
		require.Error(t, err)

		// 帶 key 的 i18n.Error(error.io.file_not_found)
		var keyed *i18n.Error

		require.ErrorAs(t, err, &keyed)
		assert.Equal(t, i18n.KeyErrorIOFileNotFound, keyed.Key)

		// Test writing to invalid path(逸出 OutputDir 的檔名被拒)
		_, err = csvHandler.WriteFileCSV(io.WriteRequest{Filename: "../../invalid/test.csv"}, [][]string{{"test"}})
		require.Error(t, err)
	})

	t.Run("ConfigurationIntegration", func(t *testing.T) {
		// Test config validation
		err := cfg.Validate()
		assert.NoError(t, err)

		// Test invalid config
		invalidCfg := &config.AppConfig{
			ScalingFactor: -1, // Invalid
			PhaseLabels:   []string{},
			Precision:     20, // Invalid
			OutputFormat:  "invalid",
			InputDir:      "",
			OutputDir:     "",
			OperateDir:    "",
		}

		err = invalidCfg.Validate()
		assert.Error(t, err)

		// Test config save/load
		configPath := filepath.Join(tempDir, "test_config.json")
		err = cfg.SaveConfigAtomic(configPath)
		require.NoError(t, err)

		loadedCfg, err := config.LoadConfig(configPath)
		require.NoError(t, err)
		assert.Equal(t, cfg.ScalingFactor, loadedCfg.ScalingFactor)
		assert.Equal(t, cfg.PhaseLabels, loadedCfg.PhaseLabels)
	})

	t.Run("LoggingIntegration", func(_ *testing.T) {
		logger := logging.GetLogger("integration_test")

		// Test different log levels
		logger.Debug("debug message")
		logger.Info("info message")
		logger.Warn("warn message")

		// Test error logging with a keyed i18n.Error
		keyedErr := i18n.NewError(i18n.KeyErrorIOFileNotFound)
		logger.Error("operation failed", keyedErr)

		// Test context logging
		contextLogger := logger.WithContext("operation", "test").WithContext("file", "test.csv")
		contextLogger.Info("processing file")
	})

	t.Run("LargeDatasetHandling", func(t *testing.T) {
		// Create a larger dataset
		largeData := [][]string{
			{"Time", "Ch1", "Ch2", "Ch3"},
		}

		// Add 1000 data points
		for i := 0; i < 1000; i++ {
			row := []string{
				fmt.Sprintf("%.3f", float64(i)*0.001),
				fmt.Sprintf("%.1f", float64(i%100+50)),
				fmt.Sprintf("%.1f", float64((i*2)%150+25)),
				fmt.Sprintf("%.1f", float64((i*3)%200+30)),
			}
			largeData = append(largeData, row)
		}

		csvHandler := io.NewCSVHandler(cfg)
		largeFilePath, err := csvHandler.WriteFileCSV(io.WriteRequest{Filename: "large_test.csv"}, largeData)
		require.NoError(t, err)

		// Test processing large dataset
		calculator := calculator.NewMaxMeanCalculator(cfg.ScalingFactor)
		results, err := calculator.CalculateFromRawData(context.Background(), largeData, 10)
		require.NoError(t, err)
		assert.Len(t, results, 3) // Three channels

		// Verify performance is reasonable (should complete quickly)
		// This is a basic performance check
		records, err := csvHandler.ReadCSV(largeFilePath)
		require.NoError(t, err)
		assert.Len(t, records, 1001) // Header + 1000 data rows
	})
}

// TestIntegrationErrorRecovery tests error recovery scenarios.
func TestIntegrationErrorRecovery(t *testing.T) {
	tempDir := t.TempDir()
	inputDir := filepath.Join(tempDir, "input")
	outputDir := filepath.Join(tempDir, "output")

	require.NoError(t, os.MkdirAll(inputDir, fsperm.DirPerm))
	require.NoError(t, os.MkdirAll(outputDir, fsperm.DirPerm))

	cfg := &config.AppConfig{
		ScalingFactor: 10,
		PhaseLabels:   []string{"Phase1"},
		Precision:     2,
		OutputFormat:  "csv",
		BOMEnabled:    false,
		InputDir:      inputDir,
		OutputDir:     outputDir,
		OperateDir:    tempDir,
	}

	t.Run("RecoveryFromBadCSVData", func(t *testing.T) {
		// Create CSV with inconsistent columns
		badData := [][]string{
			{"Time", "Ch1", "Ch2"},
			{"0.1", "100"}, // Missing column
			{"0.2", "120", "50"},
			{"0.3", "110", "55", "extra"}, // Extra column
		}

		csvHandler := io.NewCSVHandler(cfg)

		// Write bad data (this should work)
		badFilePath, err := csvHandler.WriteFileCSV(io.WriteRequest{Filename: "bad_data.csv"}, badData)
		require.NoError(t, err)

		// Reading should fail: 欄數不一致先被 csv.Reader(FieldsPerRecord)擋下
		_, err = csvHandler.ReadCSV(badFilePath)
		require.Error(t, err)

		var keyed *i18n.Error

		require.ErrorAs(t, err, &keyed)
		assert.Equal(t, i18n.KeyErrorIOReadCSVDataFailed, keyed.Key)
	})

	t.Run("RecoveryFromInvalidNumbers", func(t *testing.T) {
		// Create CSV with invalid numeric data
		invalidData := [][]string{
			{"Time", "Ch1"},
			{"0.1", "100"},
			{"invalid", "120"},      // Invalid time
			{"0.3", "not_a_number"}, // Invalid channel data
		}

		csvHandler := io.NewCSVHandler(cfg)
		_, err := csvHandler.WriteFileCSV(io.WriteRequest{Filename: "invalid_numbers.csv"}, invalidData)
		require.NoError(t, err)

		// Calculator should handle parsing errors gracefully
		calculator := calculator.NewMaxMeanCalculator(cfg.ScalingFactor)
		_, err = calculator.CalculateFromRawData(context.Background(), invalidData, 2)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "解析")
	})
}

// TestIntegrationConcurrentOperations tests concurrent file operations.
func TestIntegrationConcurrentOperations(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping concurrent operations test in short mode")
	}

	tempDir := t.TempDir()
	inputDir := filepath.Join(tempDir, "input")
	outputDir := filepath.Join(tempDir, "output")

	require.NoError(t, os.MkdirAll(inputDir, fsperm.DirPerm))
	require.NoError(t, os.MkdirAll(outputDir, fsperm.DirPerm))

	cfg := &config.AppConfig{
		ScalingFactor: 10,
		PhaseLabels:   []string{"Phase1"},
		Precision:     2,
		OutputFormat:  "csv",
		BOMEnabled:    false,
		InputDir:      inputDir,
		OutputDir:     outputDir,
		OperateDir:    tempDir,
	}

	t.Run("ConcurrentFileOperations", func(t *testing.T) {
		csvHandler := io.NewCSVHandler(cfg)

		// Create multiple test files concurrently
		const numFiles = 5
		done := make(chan bool, numFiles)

		for i := 0; i < numFiles; i++ {
			go func(fileNum int) {
				defer func() { done <- true }()

				testData := [][]string{
					{"Time", "Ch1"},
					{"0.1", fmt.Sprintf("%.1f", float64(fileNum*10+100))},
					{"0.2", fmt.Sprintf("%.1f", float64(fileNum*10+110))},
				}

				filePath, err := csvHandler.WriteFileCSV(
					io.WriteRequest{Filename: fmt.Sprintf("concurrent_test_%d.csv", fileNum)}, testData)
				assert.NoError(t, err)

				// Read back the file
				records, err := csvHandler.ReadCSV(filePath)
				assert.NoError(t, err)
				assert.Len(t, records, 3)
			}(i)
		}

		// Wait for all operations to complete
		for i := 0; i < numFiles; i++ {
			<-done
		}
	})
}
