package timesheet

import (
	"time"
	_ "time/tzdata"
)

func monthComplete(year, month int) bool {
	location, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return false
	}
	now := time.Now().In(location)
	return year < now.Year() || (year == now.Year() && month < int(now.Month()))
}
