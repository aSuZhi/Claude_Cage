package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"
)

const settingsBodyTimeout = 10 * time.Second
const settingsBodyLimit = 64 << 10

type settingsSubmission struct {
	Settings
	SaveStaticDraft bool `json:"save_static_draft"`
	present         [][]int
}

// Parse and type-check all values before waiting for the operation lock.
// Retain field indices so the same request can be merged onto the current
// preferences both at admission and when the job acquires the lock.
func readSettingsRequest(w http.ResponseWriter, r *http.Request, timeout time.Duration) (settingsSubmission, bool) {
	var value settingsSubmission
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "需要 JSON 请求", http.StatusUnsupportedMediaType)
		return value, false
	}
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(timeout)
	connDeadline := controller.SetReadDeadline(deadline) == nil
	if !connDeadline {
		body := r.Body
		timer := time.AfterFunc(timeout, func() { _ = body.Close() })
		defer timer.Stop()
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, settingsBodyLimit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			http.Error(w, jsonRequestError(err), http.StatusRequestEntityTooLarge)
		case !time.Now().Before(deadline):
			http.Error(w, "读取设置请求超时", http.StatusRequestTimeout)
		default:
			http.Error(w, jsonRequestError(err), http.StatusBadRequest)
		}
		return value, false
	}
	if connDeadline {
		_ = controller.SetReadDeadline(time.Time{})
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&value); err != nil {
		http.Error(w, jsonRequestError(err), http.StatusBadRequest)
		return value, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		http.Error(w, "设置请求必须是 JSON 对象", http.StatusBadRequest)
		return value, false
	}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[Settings]()) {
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		for key, input := range fields {
			// Match the typed decoder, including legacy case variants. JSON
			// null clears a slice but has no effect on scalar/struct fields.
			if tag != "" && strings.EqualFold(key, tag) && (field.Type.Kind() == reflect.Slice || string(input) != "null") {
				value.present = append(value.present, field.Index)
				break
			}
		}
	}
	return value, true
}

func (v settingsSubmission) merge(current Settings) Settings {
	source, target := reflect.ValueOf(v.Settings), reflect.ValueOf(&current).Elem()
	for _, index := range v.present {
		target.FieldByIndex(index).Set(source.FieldByIndex(index))
	}
	return current
}
