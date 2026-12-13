package domain

import "strconv"

// lastApplied is the annotation kubectl apply keeps: the whole applied
// object, which can hold a secret's text.
const lastApplied = "kubectl.kubernetes.io/last-applied-configuration"

// StripSensitive removes from an object what must not be shown or copied
// and what only makes noise, in place:
//
//   - a Secret's data and stringData keep their keys; each value becomes its
//     size ("<24 bytes>"). There is no way to ask for the values;
//   - metadata.managedFields and the last-applied-configuration annotation are
//     dropped.
//
// Every implementation of ports.ResourceReader calls it before an object
// leaves it (docs/plan/M28-resource-browser.md §8, architecture rule 10).
func StripSensitive(kind ResourceKind, fields map[string]any) {
	if fields == nil {
		return
	}
	if meta := FieldMap(fields, "metadata"); meta != nil {
		delete(meta, "managedFields")
		if ann := FieldMap(meta, "annotations"); ann != nil {
			delete(ann, lastApplied)
			if len(ann) == 0 {
				delete(meta, "annotations")
			}
		}
	}
	if kind.Kind == "Secret" && kind.Group == "" || FieldString(fields, "kind") == "Secret" && FieldString(fields, "apiVersion") == "v1" {
		for _, k := range []string{"data", "stringData"} {
			if data := FieldMap(fields, k); data != nil {
				for name, v := range data {
					data[name] = "<" + strconv.Itoa(valueSize(k, v)) + " bytes>"
				}
			}
		}
	}
}

// valueSize is the size of a secret value: the decoded size for base64 data
// (an estimate from the encoded length), the text length for stringData.
func valueSize(field string, v any) int {
	s, _ := v.(string)
	if field == "stringData" {
		return len(s)
	}
	n := len(s) / 4 * 3
	for i := len(s) - 1; i >= 0 && s[i] == '='; i-- {
		n--
	}
	return max(n, 0)
}
