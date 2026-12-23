package proxy

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Only accept the connection limits used in share links. Passing an opaque
// extra object to Xray would also allow nested transports and remote headers.
func parseXHTTPExtra(raw string) (map[string]any, error) {
	var extra map[string]any
	if len(raw) > 4096 || json.Unmarshal([]byte(raw), &extra) != nil || len(extra) != 1 {
		return nil, errors.New("XHTTP extra должен содержать только объект xmux")
	}
	xmux, ok := extra["xmux"].(map[string]any)
	if !ok || len(xmux) == 0 {
		return nil, errors.New("в XHTTP extra поддерживается только непустой объект xmux")
	}
	var connections, concurrency bool
	for key, value := range xmux {
		switch key {
		case "maxConcurrency", "maxConnections", "cMaxReuseTimes", "hMaxRequestTimes", "hMaxReusableSecs", "hKeepAlivePeriod":
		default:
			return nil, errors.New("неизвестное поле XHTTP extra.xmux")
		}
		limit, valid := xmuxUpperLimit(value, key != "hKeepAlivePeriod")
		if !valid {
			return nil, errors.New("некорректное значение XHTTP extra.xmux." + key)
		}
		if key == "maxConnections" {
			connections = limit > 0
		}
		if key == "maxConcurrency" {
			concurrency = limit > 0
		}
	}
	if connections && concurrency {
		return nil, errors.New("в XHTTP xmux нельзя одновременно задавать maxConnections и maxConcurrency")
	}
	return extra, nil
}

func xmuxUpperLimit(value any, allowRange bool) (int, bool) {
	switch v := value.(type) {
	case float64:
		return int(v), v >= 0 && v <= 2147483647 && float64(int(v)) == v
	case string:
		if !allowRange {
			return 0, false
		}
		lo, hi, pair := strings.Cut(v, "-")
		a, err := strconv.ParseUint(lo, 10, 31)
		if err != nil {
			return 0, false
		}
		if !pair {
			return int(a), true
		}
		b, err := strconv.ParseUint(hi, 10, 31)
		return int(b), err == nil && a <= b
	}
	return 0, false
}
