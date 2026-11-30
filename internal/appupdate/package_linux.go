package appupdate

import (
	"context"
	"errors"
)

func FetchLinuxPackage(context.Context, string, State, func(State)) (State, error) {
	return disabledState(), errors.New(DisabledMessage)
}
