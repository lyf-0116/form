package form

import (
	"net/url"
	"strings"
	"testing"

	. "github.com/go-playground/assert/v2"
)

func decodeErrors(t *testing.T, err error) DecodeErrors {
	t.Helper()
	errs, ok := err.(DecodeErrors)
	if !ok {
		t.Fatalf("Decode returned %T (%v), want DecodeErrors", err, err)
	}
	return errs
}

// The headline report: a money column with one bad value used to decode as
// [100, 0, 300] with a single parent-keyed error. The whole group must now be
// rejected and the failure reported at its element path.
func TestDecoderSliceRepeatedValueAtomicAndElementErrors(t *testing.T) {
	var dst struct {
		Amounts []int
		Money   []float64
	}

	err := NewDecoder().Decode(&dst, url.Values{
		"Amounts": {"100", "abc", "300"},
		"Money":   {"1.5", "bad", "2.5"},
	})
	errs := decodeErrors(t, err)
	Equal(t, len(errs), 2)

	Equal(t, dst.Amounts, []int(nil))
	Equal(t, dst.Money, []float64(nil))

	Equal(t, errs["Amounts[1]"].Error(), "invalid integer value 'abc' type 'int' namespace 'Amounts[1]'")
	Equal(t, errs["Money[1]"].Error(), "invalid float value 'bad' type 'float64' namespace 'Money[1]'")

	rendered := errs.Error()
	if !strings.Contains(rendered, "Field Namespace:Amounts[1] ERROR:invalid integer value 'abc'") {
		t.Fatalf("Error() missing element line:\n%s", rendered)
	}
}

// Every failing repeated value must survive under its own element key instead
// of later errors overwriting earlier ones at the shared parent key.
func TestDecoderSliceRepeatedValueEveryElementErrorKept(t *testing.T) {
	var dst struct{ Amounts []int }

	err := NewDecoder().Decode(&dst, url.Values{"Amounts": {"abc", "def", "ghi"}})
	errs := decodeErrors(t, err)
	Equal(t, len(errs), 3)
	Equal(t, dst.Amounts, []int(nil))

	Equal(t, errs["Amounts[0]"].Error(), "invalid integer value 'abc' type 'int' namespace 'Amounts[0]'")
	Equal(t, errs["Amounts[1]"].Error(), "invalid integer value 'def' type 'int' namespace 'Amounts[1]'")
	Equal(t, errs["Amounts[2]"].Error(), "invalid integer value 'ghi' type 'int' namespace 'Amounts[2]'")
}

// Repeated-value and indexed syntax must produce identical per-element paths
// and verdicts; the choice of syntax must not change error granularity.
func TestDecoderSliceSyntaxGranularityParity(t *testing.T) {
	natural := struct{ Amounts []int }{}
	indexed := struct{ Amounts []int }{}

	naturalErr := NewDecoder().Decode(&natural, url.Values{"Amounts": {"100", "abc", "300"}})
	indexedErr := NewDecoder().Decode(&indexed, url.Values{
		"Amounts[0]": {"100"},
		"Amounts[1]": {"abc"},
		"Amounts[2]": {"300"},
	})

	naturalErrs := decodeErrors(t, naturalErr)
	indexedErrs := decodeErrors(t, indexedErr)
	Equal(t, len(naturalErrs), len(indexedErrs))
	for key, naturalErr := range naturalErrs {
		indexedErr, ok := indexedErrs[key]
		if !ok {
			t.Fatalf("indexed syntax missing key %q (natural has %v)", key, naturalErrs)
		}
		Equal(t, naturalErr.Error(), indexedErr.Error())
	}
	Equal(t, natural.Amounts, indexed.Amounts)
	Equal(t, natural.Amounts, []int(nil))
}

// A fully valid repeated group still lands, including append onto a prefilled
// slice using the library's existing append semantics.
func TestDecoderSliceValidGroupLands(t *testing.T) {
	var fresh struct{ Amounts []int }
	Equal(t, NewDecoder().Decode(&fresh, url.Values{"Amounts": {"1", "2", "3"}}), nil)
	Equal(t, fresh.Amounts, []int{1, 2, 3})

	prefilled := struct{ Amounts []int }{Amounts: []int{9, 9}}
	Equal(t, NewDecoder().Decode(&prefilled, url.Values{"Amounts": {"1", "2"}}), nil)
	Equal(t, prefilled.Amounts, []int{9, 9, 1, 2})
}

// Empty values are resolved by the unified three-state rule: absent slots are
// not written, an explicit empty scalar for a typed numeric/bool slot is
// illegal and rejects the group, while an empty string remains a valid string.
func TestDecoderSliceEmptyValueStates(t *testing.T) {
	var nums struct{ Amounts []int }
	errs := decodeErrors(t, NewDecoder().Decode(&nums, url.Values{"Amounts": {"100", "", "300"}}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Amounts[1]"].Error(), "invalid integer value '' type 'int' namespace 'Amounts[1]'")
	Equal(t, nums.Amounts, []int(nil))

	var flags struct{ Flags []bool }
	errs = decodeErrors(t, NewDecoder().Decode(&flags, url.Values{"Flags": {"true", "", "false"}}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Flags[1]"].Error(), "invalid boolean value '' type 'bool' namespace 'Flags[1]'")
	Equal(t, flags.Flags, []bool(nil))

	var tags struct{ Tags []string }
	Equal(t, NewDecoder().Decode(&tags, url.Values{"Tags": {"a", "", "b"}}), nil)
	Equal(t, tags.Tags, []string{"a", "", "b"})

	// A key present with an empty value list is still "absent" and stays quiet.
	var emptyList struct{ Items []string }
	Equal(t, NewDecoder().Decode(&emptyList, url.Values{"Items": {}}), nil)
	Equal(t, emptyList.Items, []string(nil))
}

// Indexed groups are atomic too: one bad index rejects the whole slice and the
// failure is kept at the indexed element path.
func TestDecoderIndexedSliceAtomic(t *testing.T) {
	var dst struct{ Items []int }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{
		"Items[0]": {"100"},
		"Items[1]": {"abc"},
		"Items[2]": {"300"},
	}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Items[1]"].Error(), "invalid integer value 'abc' type 'int' namespace 'Items[1]'")
	Equal(t, dst.Items, []int(nil))
}

// Rejecting an indexed group must not mutate a prefilled destination through a
// shared backing array; the full existing length and tail are preserved.
func TestDecoderIndexedSlicePrefilledUnchangedOnFailure(t *testing.T) {
	dst := struct{ Items []int }{Items: []int{1, 2, 3, 4}}
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{
		"Items[0]": {"100"},
		"Items[1]": {"bad"},
		"Items[3]": {"400"},
	}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Items[1]"].Error(), "invalid integer value 'bad' type 'int' namespace 'Items[1]'")
	Equal(t, dst.Items, []int{1, 2, 3, 4})
}

// A pointer-to-slice follows the same verdict: an invalid group never swaps
// the pointer in.
func TestDecoderPointerToSliceInvalidNotSwapped(t *testing.T) {
	var dst struct{ Amounts *[]int }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{"Amounts": {"100", "abc", "300"}}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Amounts[1]"] != nil, true)
	Equal(t, dst.Amounts, (*[]int)(nil))

	var ok struct{ Amounts *[]int }
	Equal(t, NewDecoder().Decode(&ok, url.Values{"Amounts": {"1", "2"}}), nil)
	NotEqual(t, ok.Amounts, nil)
	Equal(t, *ok.Amounts, []int{1, 2})
}

// Positional arrays use the same atomic rule and element-path errors.
func TestDecoderArrayRepeatedValueAtomic(t *testing.T) {
	var dst struct{ Amounts [3]int }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{"Amounts": {"100", "abc", "300"}}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Amounts[1]"].Error(), "invalid integer value 'abc' type 'int' namespace 'Amounts[1]'")
	Equal(t, dst.Amounts, [3]int{})
}

// Structural index errors (a non-numeric bracket token) remain group-level
// errors keyed by the parent namespace, while a sibling valid index does not
// cause the group to partially land.
func TestDecoderStructuralIndexErrorStaysParentKey(t *testing.T) {
	var dst struct{ Items []string }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{
		"Items[q]": {"x"},
		"Items[0]": {"ok"},
	}))
	Equal(t, len(errs), 1)
	Equal(t, errs["Items"].Error(), "invalid slice index 'q'")
	_, hasElementKey := errs["Items[q]"]
	Equal(t, hasElementKey, false)
	Equal(t, dst.Items, []string(nil))
}

// Missing indices keep their slots (no position shift) and valid sparse indexed
// data decodes exactly at the declared positions.
func TestDecoderSparseIndexedSlicePositionsStable(t *testing.T) {
	var dst struct{ Items []string }
	Equal(t, NewDecoder().Decode(&dst, url.Values{
		"Items[0]": {"zero"},
		"Items[2]": {"two"},
	}), nil)
	Equal(t, dst.Items, []string{"zero", "", "two"})
}

// An absent collection behind a pointer is still "absent": the pointer is not
// allocated or swapped.
func TestDecoderAbsentPointerToArrayNotAllocated(t *testing.T) {
	var dst struct{ Items *[2]string }
	Equal(t, NewDecoder().Decode(&dst, url.Values{"Other": {"x"}}), nil)
	Equal(t, dst.Items, (*[2]string)(nil))
}

// When every map key is invalid the fresh map is not landed on the field.
func TestDecoderMapAllBadKeysKeepsNil(t *testing.T) {
	var dst struct{ M map[int]string }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{"M[bad]": {"v"}}))
	Equal(t, len(errs), 1)
	Equal(t, errs["M"].Error(), "invalid integer value 'bad' type 'int' namespace 'M'")
	Equal(t, dst.M, map[int]string(nil))
}

// A map with one valid and one invalid value keeps the accepted entry and
// reports the bad value at its element path (maps remain keyed/partial).
func TestDecoderMapPartialValueErrors(t *testing.T) {
	var dst struct{ M map[string]int }
	errs := decodeErrors(t, NewDecoder().Decode(&dst, url.Values{
		"M[ok]":  {"42"},
		"M[bad]": {"abc"},
	}))
	Equal(t, len(errs), 1)
	Equal(t, errs["M[bad]"].Error(), "invalid integer value 'abc' type 'int' namespace 'M[bad]'")
	Equal(t, dst.M, map[string]int{"ok": 42})
}
