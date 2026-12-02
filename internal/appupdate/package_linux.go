package appupdate

import (
	"context"
	"errors"
)

func FetchLinuxPackage(_ context.Context, _ string, state State, _ func(State)) (State, error) {
	return state, errors.New("此发行版仅提供 Windows 应用更新。")
}
