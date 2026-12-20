package tools

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// DiffEntry describes a single difference between two JSON documents.
type DiffEntry struct {
	Path  string `json:"path"`
	Kind  string `json:"kind"` // "added", "removed", "changed", "line"
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

// DiffResult summarizes a JSON comparison.
type DiffResult struct {
	Equal           bool        `json:"equal"`
	Semantic        bool        `json:"semantic"`
	Differences     []DiffEntry `json:"differences"`
	FormattedLeft   string      `json:"formatted_left"`
	FormattedRight  string      `json:"formatted_right"`
}

// Compare compares two JSON documents. When semantic is true, key order is ignored
// and structural differences are computed recursively with JSON Pointer paths.
// When semantic is false, formatted lines are compared side-by-side.
func Compare(leftInput, rightInput string, semantic bool) (DiffResult, error) {
	if vr := Validate(leftInput); !vr.Valid {
		return DiffResult{}, fmt.Errorf("left JSON invalid: %s %s", vr.Message, vr.Hint)
	}
	if vr := Validate(rightInput); !vr.Valid {
		return DiffResult{}, fmt.Errorf("right JSON invalid: %s %s", vr.Message, vr.Hint)
	}

	var leftVal, rightVal any
	_ = json.Unmarshal([]byte(leftInput), &leftVal)
	_ = json.Unmarshal([]byte(rightInput), &rightVal)

	var fmtLeft, fmtRight string
	if semantic {
		// Sort keys for clean side-by-side viewing in semantic mode.
		fmtLeft, _ = SortKeys(leftInput, false, "2")
		fmtRight, _ = SortKeys(rightInput, false, "2")
	} else {
		fmtLeft, _ = Format(leftInput, "2")
		fmtRight, _ = Format(rightInput, "2")
	}

	var diffs []DiffEntry
	if semantic {
		diffValues(leftVal, rightVal, "", &diffs)
		sort.Slice(diffs, func(i, j int) bool { return diffs[i].Path < diffs[j].Path })
	} else {
		leftLines := strings.Split(fmtLeft, "\n")
		rightLines := strings.Split(fmtRight, "\n")
		maxLen := len(leftLines)
		if len(rightLines) > maxLen {
			maxLen = len(rightLines)
		}
		for i := 0; i < maxLen; i++ {
			var l, r string
			if i < len(leftLines) {
				l = leftLines[i]
			}
			if i < len(rightLines) {
				r = rightLines[i]
			}
			if l != r {
				diffs = append(diffs, DiffEntry{
					Path:  fmt.Sprintf("line %d", i+1),
					Kind:  "changed",
					Left:  l,
					Right: r,
				})
			}
		}
	}

	if diffs == nil {
		diffs = []DiffEntry{}
	}

	return DiffResult{
		Equal:          len(diffs) == 0,
		Semantic:       semantic,
		Differences:    diffs,
		FormattedLeft:  fmtLeft,
		FormattedRight: fmtRight,
	}, nil
}

func diffValues(left, right any, ptr string, out *[]DiffEntry) {
	if reflect.DeepEqual(left, right) {
		return
	}

	lm, lObj := left.(map[string]any)
	rm, rObj := right.(map[string]any)
	if lObj && rObj {
		keySet := make(map[string]struct{}, len(lm)+len(rm))
		for k := range lm {
			keySet[k] = struct{}{}
		}
		for k := range rm {
			keySet[k] = struct{}{}
		}
		keys := make([]string, 0, len(keySet))
		for k := range keySet {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for _, k := range keys {
			childPtr := joinPtr(ptr, k)
			lv, lOk := lm[k]
			rv, rOk := rm[k]
			switch {
			case lOk && !rOk:
				*out = append(*out, DiffEntry{Path: childPtr, Kind: "removed", Left: compactJSON(lv)})
			case !lOk && rOk:
				*out = append(*out, DiffEntry{Path: childPtr, Kind: "added", Right: compactJSON(rv)})
			default:
				diffValues(lv, rv, childPtr, out)
			}
		}
		return
	}

	la, lArr := left.([]any)
	ra, rArr := right.([]any)
	if lArr && rArr {
		maxLen := len(la)
		if len(ra) > maxLen {
			maxLen = len(ra)
		}
		for i := 0; i < maxLen; i++ {
			childPtr := joinPtr(ptr, strconv.Itoa(i))
			switch {
			case i >= len(la):
				*out = append(*out, DiffEntry{Path: childPtr, Kind: "added", Right: compactJSON(ra[i])})
			case i >= len(ra):
				*out = append(*out, DiffEntry{Path: childPtr, Kind: "removed", Left: compactJSON(la[i])})
			default:
				diffValues(la[i], ra[i], childPtr, out)
			}
		}
		return
	}

	path := ptr
	if path == "" {
		path = "/"
	}
	*out = append(*out, DiffEntry{
		Path:  path,
		Kind:  "changed",
		Left:  compactJSON(left),
		Right: compactJSON(right),
	})
}

func joinPtr(base, seg string) string {
	seg = strings.ReplaceAll(seg, "~", "~0")
	seg = strings.ReplaceAll(seg, "/", "~1")
	return base + "/" + seg
}

func compactJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
