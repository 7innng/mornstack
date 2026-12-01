package model

import "time"

const DateLayout = "2006-01-02"

func CheckDate(date string) error {
	if _, err := time.Parse(DateLayout, date); err != nil {
		return NewError(InvalidInput, "Target date must be YYYY-MM-DD.")
	}
	return nil
}

func ResolveDate(date string, choice DateChoice, now time.Time) (string, error) {
	switch {
	case date != "" && choice == "":
		return date, CheckDate(date)
	case date == "" && choice == Today:
		return now.Format(DateLayout), nil
	case date == "" && choice == Tomorrow:
		return now.AddDate(0, 0, 1).Format(DateLayout), nil
	default:
		return "", NewError(InvalidInput, "Choose today, tomorrow, or a target date.")
	}
}
