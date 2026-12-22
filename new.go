package heligo

import (
	"errors"
	"reflect"
	"time"
)

var errUninitialized = errors.New("heligo: initialize Helicorder with New")

// New accepts a BlockDataProvider, StreamingDataProvider or DataProvider,
// in that order of preference.
func New(dataProvider Metadata, hoursTickSpan, minutesTickSpan time.Duration) (Helicorder, error) {
	if v := reflect.ValueOf(dataProvider); v.Kind() == reflect.Pointer && v.IsNil() {
		return Helicorder{}, errors.New("nil data provider")
	}
	switch dataProvider.(type) {
	case BlockDataProvider, StreamingDataProvider, DataProvider:
	default:
		return Helicorder{}, errors.New("provider must implement StreamBlocks, StreamPlotData or GetPlotData")
	}
	if minutesTickSpan < time.Minute || minutesTickSpan >= time.Hour || minutesTickSpan%time.Minute != 0 || time.Hour%minutesTickSpan != 0 {
		return Helicorder{}, errors.New("row span must be a whole number of minutes below 60 dividing one hour")
	}
	if hoursTickSpan < time.Hour || hoursTickSpan > 24*time.Hour || hoursTickSpan%time.Hour != 0 {
		return Helicorder{}, errors.New("plot span must be 1-24 whole hours")
	}
	return Helicorder{dataProvider: dataProvider, hoursTickSpan: hoursTickSpan, minutesTickSpan: minutesTickSpan}, nil
}
