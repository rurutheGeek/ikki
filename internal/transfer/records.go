package transfer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/rurutheGeek/ikki/internal/plugins"
	"github.com/rurutheGeek/ikki/internal/store"
)

// maxRecord bounds one record, like every other value a plugin keeps.
const maxRecord = 1 << 20

// UnmarshalJSON also keeps the lists that are not ikki's own, for the plugins
// that declare them.
func (e *CompleteExport) UnmarshalJSON(b []byte) error {
	type plain CompleteExport
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	e.Records = map[string][]json.RawMessage{}
	for name, v := range all {
		var list []json.RawMessage
		if !slices.Contains(plugins.OwnSections, name) && json.Unmarshal(v, &list) == nil && len(list) > 0 {
			e.Records[name] = list
		}
	}
	return nil
}

func (e CompleteExport) MarshalJSON() ([]byte, error) {
	type plain CompleteExport
	b, err := json.Marshal(plain(e))
	if err != nil || len(e.Records) == 0 {
		return b, err
	}
	more, err := json.Marshal(e.Records)
	if err != nil || string(b) == "{}" {
		return more, err
	}
	return append(append(b[:len(b)-1], ','), more[1:]...), nil
}

// recordKey is the key a plugin finds a record under: "name:id". An id that
// does not fit into a key is replaced by its hash.
func recordKey(kind store.RecordKind, record json.RawMessage) string {
	var v any
	if json.Unmarshal(record, &v) != nil {
		return ""
	}
	for _, part := range strings.Split(kind.Key, ".") {
		m, _ := v.(map[string]any)
		v = m[part]
	}
	id := ""
	switch x := v.(type) {
	case string:
		id = x
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil { // one moment has several spellings
			id = t.UTC().Format(time.RFC3339Nano)
		}
	case float64:
		id = fmt.Sprint(x)
	}
	if id == "" {
		return ""
	}
	key := kind.Name + ":" + id
	if !plugins.DataKey.MatchString(key) {
		sum := sha256.Sum256([]byte(id))
		key = kind.Name + ":" + hex.EncodeToString(sum[:16])
	}
	return key
}

// applyRecords hands records to the plugins they belong to, and turns those
// plugins on. A record that is already there stays as it is. What belongs to no
// installed plugin is reported: a second import after adding it brings it in.
func applyRecords(ctx context.Context, st *store.Store, userID string, in CompleteExport, res *Result) error {
	if st.Records == nil || len(in.Records) == 0 {
		return nil
	}
	have := map[string]map[string]json.RawMessage{}
	var used []string
	kinds := st.Records()
	for _, name := range slices.Sorted(maps.Keys(in.Records)) {
		if !slices.ContainsFunc(kinds, func(k store.RecordKind) bool { return k.Name == name }) {
			res.NoPlugin = append(res.NoPlugin, name)
		}
	}
	for _, kind := range kinds {
		for _, record := range in.Records[kind.Name] {
			if have[kind.Plugin] == nil {
				var err error
				if have[kind.Plugin], err = st.PluginData(ctx, userID, kind.Plugin, ""); err != nil {
					return err
				}
			}
			key := recordKey(kind, record)
			if key == "" {
				res.Failed = append(res.Failed, fmt.Sprintf("%s: a record has no %s", kind.Name, kind.Key))
				continue
			}
			if _, ok := have[kind.Plugin][key]; ok {
				continue
			}
			if len(record) > maxRecord {
				res.Failed = append(res.Failed, fmt.Sprintf("%s: more than 1 MB", key))
				continue
			}
			if err := st.SetPluginValue(ctx, userID, kind.Plugin, key, record); err != nil {
				return err
			}
			have[kind.Plugin][key] = record
			res.Records++
			if !slices.Contains(used, kind.Plugin) {
				used = append(used, kind.Plugin)
			}
		}
	}
	if len(used) == 0 {
		return nil
	}
	u, err := st.User(ctx, userID)
	if err != nil {
		return err
	}
	for _, id := range used {
		if !u.Preferences.PluginOn(id) {
			u.Preferences = u.Preferences.WithPlugin(id, true)
		}
	}
	return st.SetPreferences(ctx, userID, u.Preferences)
}

// exportRecords collects what plugins declare as records.
func exportRecords(ctx context.Context, st *store.Store, userID string) (map[string][]json.RawMessage, error) {
	if st.Records == nil {
		return nil, nil
	}
	out := map[string][]json.RawMessage{}
	for _, kind := range st.Records() {
		data, err := st.PluginData(ctx, userID, kind.Plugin, kind.Name+":")
		if err != nil {
			return nil, err
		}
		for _, key := range slices.Sorted(maps.Keys(data)) {
			out[kind.Name] = append(out[kind.Name], data[key])
		}
	}
	return out, nil
}
