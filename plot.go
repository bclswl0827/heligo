package heligo

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

func (h *Helicorder) Plot(date time.Time, workers, maxSamples int, scaleFactor, lineWidth float64, colorScheme ColorScheme) error {
	if colorScheme == nil {
		colorScheme = &defaultColorScheme{}
	}

	if maxSamples < 100 {
		return errors.New("maxSamples must be greater than 100")
	}

	if lineWidth < 0.1 {
		return errors.New("lineWidth must be greater than 0.1")
	}

	if workers < 1 {
		return errors.New("workers must be greater than 0")
	}

	date = date.UTC()
	plotDate := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)

	// Set plot title
	h.plotCtx.Title.Text = fmt.Sprintf(
		"%s / %s / %s %s %s %s",
		h.dataProvider.GetPlotName(),
		plotDate.UTC().Format("Jan 2, 2006"),
		h.dataProvider.GetStation(),
		h.dataProvider.GetChannel(),
		h.dataProvider.GetNetwork(),
		h.dataProvider.GetLocation(),
	)

	// Plot the data
	groupRows := int(time.Hour.Minutes() / h.minutesTickSpan.Minutes())
	totalRows := groupRows * int(h.hoursTickSpan.Hours())
	workerCount := workers
	if workerCount > totalRows {
		workerCount = totalRows
	}

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		sem  = make(chan struct{}, workerCount)
		errs = make(chan error, totalRows)
	)

	for row := totalRows; row >= 1; row-- {
		currentCol := totalRows - row
		startTime := plotDate.Add(time.Duration(currentCol) * h.minutesTickSpan)
		endTime := startTime.Add(h.minutesTickSpan)

		// Get plot data from data provider
		plotData, err := h.dataProvider.GetPlotData(startTime, endTime)
		if err != nil {
			return err
		}
		if len(plotData) == 0 {
			continue
		}
		less := func(i, j int) bool { return plotData[i].Time.Before(plotData[j].Time) }
		if !sort.SliceIsSorted(plotData, less) {
			sort.SliceStable(plotData, less)
		}

		sem <- struct{}{}
		wg.Add(1)
		go func(row int, lineData []PlotData, currentCol int) {
			defer func() {
				<-sem
				wg.Done()
			}()

			lineColor := colorScheme.GetColor(groupRows, currentCol%groupRows)
			segments, err := h.getPlotSegments(lineData, maxSamples, row, scaleFactor, lineWidth, lineColor)
			if err != nil {
				errs <- err
				return
			}

			mu.Lock()
			for _, segment := range segments {
				h.plotCtx.Add(segment)
			}
			mu.Unlock()
		}(row, plotData, currentCol)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			return err
		}
	}

	// Add expands the axes to fit the data. Restore the configured time span
	// so line rendering clips amplitudes outside the Y-axis range.
	h.plotCtx.Y.Min = 0
	h.plotCtx.Y.Max = (time.Hour.Minutes() / h.minutesTickSpan.Minutes()) * h.hoursTickSpan.Hours()

	return nil
}
