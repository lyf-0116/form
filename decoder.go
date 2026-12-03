package form

import (
	"fmt"
	"log"
	"math"
	"net/url"
	"reflect"
	"strconv"
	"time"
)

const (
	errArraySize           = "array size of '%d' is larger than the maximum currently set on the decoder of '%d'. To increase this limit please see, SetMaxArraySize(size uint)"
	errMissingStartBracket = "Invalid formatting for key '%s' missing '[' bracket"
	errMissingEndBracket   = "Invalid formatting for key '%s' missing ']' bracket"
)

type decoder struct {
	d         *Decoder
	errs      DecodeErrors
	dm        dataMap
	aliasMap  map[string]*recursiveData
	values    url.Values
	overlay   map[string][]string
	mapParsed bool
	maxKeyLen int
	namespace []byte
}

func (d *decoder) setError(namespace []byte, err error) {
	if d.errs == nil {
		d.errs = make(DecodeErrors)
	}
	d.errs[string(namespace)] = err
}

// decodeOutcome is the three-state verdict for decoding one value slot.
// It replaces the old bool that conflated "the field was touched" with
// "a value was successfully written".
type decodeOutcome uint8

const (
	// decodeAbsent means no submitted value addresses the slot; the destination
	// must be left untouched (no pointer swap, no group landing).
	decodeAbsent decodeOutcome = iota
	// decodeOK means the value was decoded successfully into the candidate.
	decodeOK
	// decodeInvalid means a present value could not be decoded. An error has
	// been recorded at the value's element path and nothing is landed.
	decodeInvalid
)

// lookupValues resolves the raw values for a namespace. The overlay carries
// the single value of a positional (unindexed) slice element under its own
// element path, so repeated-value syntax ("Items=1&Items=bad") is decoded
// with the same per-element path granularity as indexed syntax
// ("Items[0]=1&Items[1]=bad").
func (d *decoder) lookupValues(namespace string) ([]string, bool) {
	if len(d.overlay) > 0 {
		if vals, ok := d.overlay[namespace]; ok {
			return vals, true
		}
	}
	vals, ok := d.values[namespace]
	return vals, ok
}

// indexPath appends a bracket index to namespace without touching the pooled
// namespace buffer, e.g. "Items" + 1 -> "Items[1]".
func indexPath(namespace []byte, index int) []byte {
	path := make([]byte, 0, len(namespace)+8)
	path = append(path, namespace...)
	path = append(path, '[')
	path = strconv.AppendInt(path, int64(index), 10)
	path = append(path, ']')
	return path
}

// putElementValue makes one clustered (unindexed) value available under its
// synthetic element path. The element path is longer than the parent key, so
// the struct recursion length guard must be extended to cover it as well.
func (d *decoder) putElementValue(elemNS []byte, value string) {
	if len(elemNS) > d.maxKeyLen {
		d.maxKeyLen = len(elemNS)
	}
	d.overlay[string(elemNS)] = []string{value}
}

func mergeOutcome(outcomes ...decodeOutcome) decodeOutcome {
	merged := decodeAbsent
	for _, outcome := range outcomes {
		if outcome == decodeInvalid {
			return decodeInvalid
		}
		if outcome == decodeOK {
			merged = decodeOK
		}
	}
	return merged
}

func (d *decoder) findAlias(ns string) *recursiveData {
	if d.aliasMap != nil {
		return d.aliasMap[ns]
	}
	return nil
}

func (d *decoder) parseMapData() {
	// already parsed
	if d.mapParsed {
		return
	}
	d.mapParsed = true

	d.maxKeyLen = 0
	d.dm = d.dm[0:0]

	if d.aliasMap == nil {
		d.aliasMap = make(map[string]*recursiveData)
	} else {
		clear(d.aliasMap)
	}

	var i int
	var idx int
	var l int
	var insideBracket bool
	var rd *recursiveData
	var isNum bool

	for k := range d.values {

		if len(k) > d.maxKeyLen {
			d.maxKeyLen = len(k)
		}

		for i = 0; i < len(k); i++ {

			switch k[i] {
			case '[':
				idx = i
				insideBracket = true
				isNum = true
			case ']':

				if !insideBracket {
					log.Panicf(errMissingStartBracket, k)
				}

				if rd = d.findAlias(k[:idx]); rd == nil {

					l = len(d.dm) + 1

					if l > cap(d.dm) {
						dm := make(dataMap, l)
						copy(dm, d.dm)
						rd = new(recursiveData)
						dm[len(d.dm)] = rd
						d.dm = dm
					} else {
						l = len(d.dm)
						d.dm = d.dm[:l+1]
						rd = d.dm[l]
						rd.sliceLen = 0
						rd.keys = rd.keys[0:0]
					}

					rd.alias = k[:idx]
					d.aliasMap[rd.alias] = rd
				}

				// is map + key
				ke := key{
					ivalue:      -1,
					value:       k[idx+1 : i],
					searchValue: k[idx : i+1],
				}

				// is key is number, most likely array key, keep track of just in case an array/slice.
				if isNum {

					// no need to check for error, it will always pass
					// as we have done the checking to ensure
					// the value is a number ahead of time.
					var err error
					ke.ivalue, err = strconv.Atoi(ke.value)
					if err != nil {
						ke.ivalue = -1
					}

					if ke.ivalue > rd.sliceLen {
						rd.sliceLen = ke.ivalue

					}
				}

				rd.keys = append(rd.keys, ke)

				insideBracket = false
			default:
				// checking if not a number, 0-9 is 48-57 in byte, see for yourself fmt.Println('0', '1', '2', '3', '4', '5', '6', '7', '8', '9')
				if insideBracket && (k[i] > 57 || k[i] < 48) {
					isNum = false
				}
			}
		}

		// if still inside bracket, that means no ending bracket was ever specified
		if insideBracket {
			log.Panicf(errMissingEndBracket, k)
		}
	}
}

func (d *decoder) traverseStruct(v reflect.Value, typ reflect.Type, namespace []byte, idx int) decodeOutcome {

	l := len(namespace)
	first := l == 0

	// anonymous structs will still work for caching as the whole definition is stored
	// including tags
	s, ok := d.d.structCache.Get(typ)
	if !ok {
		s = d.d.structCache.parseStruct(d.d.mode, v, typ, d.d.tagName)
	}

	outcome := decodeAbsent

	for _, f := range s.fields {
		namespace = namespace[:l]

		if f.isAnonymous && d.d.embedAnonymous {
			outcome = mergeOutcome(outcome, d.setFieldByType(v.Field(f.idx), namespace, idx))
		}

		if first {
			namespace = append(namespace, f.name...)
		} else {
			namespace = append(namespace, d.d.namespacePrefix...)
			namespace = append(namespace, f.name...)
			namespace = append(namespace, d.d.namespaceSuffix...)
		}

		outcome = mergeOutcome(outcome, d.setFieldByType(v.Field(f.idx), namespace, 0))
	}

	return outcome
}

func (d *decoder) setFieldByType(current reflect.Value, namespace []byte, idx int) decodeOutcome {

	var err error
	v, kind := ExtractType(current)

	arr, ok := d.lookupValues(string(namespace))

	if d.d.customTypeFuncs != nil {

		if ok {
			if cf, ok := d.d.customTypeFuncs[v.Type()]; ok {
				val, err := cf(arr[idx:])
				if err != nil {
					d.setError(namespace, err)
					return decodeInvalid
				}

				// Set would panic on the invalid zero Value, so nil leaves the field alone.
				if val == nil {
					return decodeAbsent
				}

				v.Set(reflect.ValueOf(val))
				return decodeOK
			}
		}
	}
	switch kind {
	case reflect.Interface:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		v.Set(reflect.ValueOf(arr[idx]))
		return decodeOK

	case reflect.Pointer:
		newVal := reflect.New(v.Type().Elem())
		switch d.setFieldByType(newVal.Elem(), namespace, idx) {
		case decodeOK:
			v.Set(newVal)
			return decodeOK
		case decodeInvalid:
			return decodeInvalid
		default:
			return decodeAbsent
		}

	case reflect.String:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		v.SetString(arr[idx])
		return decodeOK

	case reflect.Uint, reflect.Uint64:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var u64 uint64
		if u64, err = strconv.ParseUint(arr[idx], 10, 64); err != nil {
			d.setError(namespace, fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetUint(u64)
		return decodeOK

	case reflect.Uint8:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var u64 uint64
		if u64, err = strconv.ParseUint(arr[idx], 10, 8); err != nil {
			d.setError(namespace, fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetUint(u64)
		return decodeOK

	case reflect.Uint16:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var u64 uint64
		if u64, err = strconv.ParseUint(arr[idx], 10, 16); err != nil {
			d.setError(namespace, fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetUint(u64)
		return decodeOK

	case reflect.Uint32:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var u64 uint64
		if u64, err = strconv.ParseUint(arr[idx], 10, 32); err != nil {
			d.setError(namespace, fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetUint(u64)
		return decodeOK

	case reflect.Int, reflect.Int64:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var i64 int64
		if i64, err = strconv.ParseInt(arr[idx], 10, 64); err != nil {
			d.setError(namespace, fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetInt(i64)
		return decodeOK

	case reflect.Int8:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var i64 int64
		if i64, err = strconv.ParseInt(arr[idx], 10, 8); err != nil {
			d.setError(namespace, fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetInt(i64)
		return decodeOK

	case reflect.Int16:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var i64 int64
		if i64, err = strconv.ParseInt(arr[idx], 10, 16); err != nil {
			d.setError(namespace, fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetInt(i64)
		return decodeOK

	case reflect.Int32:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var i64 int64
		if i64, err = strconv.ParseInt(arr[idx], 10, 32); err != nil {
			d.setError(namespace, fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetInt(i64)
		return decodeOK

	case reflect.Float32:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var f float64
		if f, err = strconv.ParseFloat(arr[idx], 32); err != nil {
			d.setError(namespace, fmt.Errorf("invalid float value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetFloat(f)
		return decodeOK

	case reflect.Float64:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var f float64
		if f, err = strconv.ParseFloat(arr[idx], 64); err != nil {
			d.setError(namespace, fmt.Errorf("invalid float value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetFloat(f)
		return decodeOK

	case reflect.Bool:
		if !ok || idx == len(arr) {
			return decodeAbsent
		}
		var b bool
		if b, err = parseBool(arr[idx]); err != nil {
			d.setError(namespace, fmt.Errorf("invalid boolean value '%s' type '%v' namespace '%s'", arr[idx], v.Type(), string(namespace)))
			return decodeInvalid
		}
		v.SetBool(b)
		return decodeOK

	case reflect.Slice:
		d.parseMapData()
		// slice elements could be mixed eg. number and non-numbers Value[0]=[]string{"10"} and Value=[]string{"10","20"}

		sliceOutcome := decodeAbsent

		// Unindexed repeated values, e.g. "Items=1&Items=bad&Items=3".
		// Every submitted element is decoded under its own positional path
		// (Items[0], Items[1], ...); the whole group is landed only when every
		// element is valid, and each failure is kept under its element path.
		if ok && len(arr) > 0 {
			var varr reflect.Value

			var ol int
			l := len(arr)

			if v.IsNil() {
				varr = reflect.MakeSlice(v.Type(), len(arr), len(arr))
			} else {

				ol = v.Len()
				l += ol

				if v.Cap() <= l {
					varr = reflect.MakeSlice(v.Type(), l, l)
				} else {
					// preserve predefined capacity, possibly for reuse after decoding
					varr = reflect.MakeSlice(v.Type(), l, v.Cap())
				}
				reflect.Copy(varr, v)
			}

			groupValid := true

			for pos := 0; pos < len(arr); pos++ {
				i := ol + pos
				elemNS := indexPath(namespace, pos)

				// Feed this one clustered value through the element path so the
				// recursive decode looks it up and reports errors at elemNS.
				d.putElementValue(elemNS, arr[pos])

				newVal := reflect.New(v.Type().Elem()).Elem()
				status := d.setFieldByType(newVal, elemNS, 0)

				delete(d.overlay, string(elemNS))

				switch status {
				case decodeInvalid:
					groupValid = false
				case decodeOK:
					varr.Index(i).Set(newVal)
				}
			}

			if groupValid {
				v.Set(varr)
				sliceOutcome = decodeOK
			} else {
				// Reject the whole group: leave the destination slice untouched.
				sliceOutcome = decodeInvalid
			}
		}

		// maybe it's an numbered array i.e. Phone[0].Number
		if rd := d.findAlias(string(namespace)); rd != nil {

			var varr reflect.Value
			var kv key
			groupValid := true

			// The required length must be representable before adding one.
			if rd.sliceLen == math.MaxInt {
				d.setError(namespace, fmt.Errorf("invalid slice index '%d'", rd.sliceLen))
				return decodeInvalid
			}
			sl := rd.sliceLen + 1

			// checking below for maxArraySize, but if array exists and already
			// has sufficient capacity allocated then we do not check as the code
			// obviously allows a capacity greater than the maxArraySize.

			if v.IsNil() {

				if sl > d.d.maxArraySize {
					d.setError(namespace, fmt.Errorf(errArraySize, sl, d.d.maxArraySize))
					return decodeInvalid
				}

				varr = reflect.MakeSlice(v.Type(), sl, sl)

			} else if v.Len() < sl {

				if v.Cap() <= sl {

					if sl > d.d.maxArraySize {
						d.setError(namespace, fmt.Errorf(errArraySize, sl, d.d.maxArraySize))
						return decodeInvalid
					}

					varr = reflect.MakeSlice(v.Type(), sl, sl)
				} else {
					varr = reflect.MakeSlice(v.Type(), sl, v.Cap())
				}

				reflect.Copy(varr, v)

			} else {
				// The existing slice already covers every indexed position. Copy
				// its full length (preserving the untouched tail) so a rejected
				// group never mutates the prefilled backing array.
				varr = reflect.MakeSlice(v.Type(), v.Len(), v.Cap())
				reflect.Copy(varr, v)
			}

			for i := 0; i < len(rd.keys); i++ {

				kv = rd.keys[i]
				newVal := reflect.New(varr.Type().Elem()).Elem()

				if kv.ivalue == -1 {
					d.setError(namespace, fmt.Errorf("invalid slice index '%s'", kv.value))
					groupValid = false
					continue
				}

				status := d.setFieldByType(newVal, append(namespace, kv.searchValue...), 0)
				if status == decodeInvalid {
					groupValid = false
					continue
				}
				if status == decodeOK {
					varr.Index(kv.ivalue).Set(newVal)
				}
			}

			if !groupValid {
				return decodeInvalid
			}

			v.Set(varr)
			sliceOutcome = mergeOutcome(sliceOutcome, decodeOK)
		}

		return sliceOutcome

	case reflect.Array:
		d.parseMapData()

		// array elements could be mixed eg. number and non-numbers Value[0]=[]string{"10"} and Value=[]string{"10","20"}

		arrayOutcome := decodeAbsent

		if ok && len(arr) > 0 {
			var varr reflect.Value
			l := len(arr)
			overCapacity := v.Len() < l
			if overCapacity {
				// more values than array capacity, ignore values over capacity as it's possible some would just want
				// to grab the first x number of elements; in the future strict mode logic should return an error
				fmt.Println("warning number of post form array values is larger than array capacity, ignoring overflow values")
			}
			varr = reflect.Indirect(reflect.New(reflect.ArrayOf(v.Len(), v.Type().Elem())))
			reflect.Copy(varr, v)

			if v.Len() < len(arr) {
				l = v.Len()
			}
			groupValid := true
			for i := 0; i < l; i++ {
				newVal := reflect.New(v.Type().Elem()).Elem()

				elemNS := indexPath(namespace, i)
				d.putElementValue(elemNS, arr[i])
				status := d.setFieldByType(newVal, elemNS, 0)
				delete(d.overlay, string(elemNS))

				if status == decodeInvalid {
					groupValid = false
					continue
				}
				if status == decodeOK {
					varr.Index(i).Set(newVal)
				}
			}
			if groupValid {
				v.Set(varr)
				arrayOutcome = decodeOK
			} else {
				return decodeInvalid
			}
		}

		// maybe it's an numbered array i.e. Phone[0].Number
		if rd := d.findAlias(string(namespace)); rd != nil {
			var varr reflect.Value
			var kv key
			groupValid := true

			overCapacity := rd.sliceLen >= v.Len()
			if overCapacity {
				// more values than array capacity, ignore values over capacity as it's possible some would just want
				// to grab the first x number of elements; in the future strict mode logic should return an error
				fmt.Println("warning number of post form array values is larger than array capacity, ignoring overflow values")
			}
			varr = reflect.Indirect(reflect.New(reflect.ArrayOf(v.Len(), v.Type().Elem())))
			reflect.Copy(varr, v)

			for i := 0; i < len(rd.keys); i++ {
				kv = rd.keys[i]
				if kv.ivalue >= v.Len() {
					continue
				}
				newVal := reflect.New(varr.Type().Elem()).Elem()

				if kv.ivalue == -1 {
					d.setError(namespace, fmt.Errorf("invalid array index '%s'", kv.value))
					groupValid = false
					continue
				}

				status := d.setFieldByType(newVal, append(namespace, kv.searchValue...), 0)
				if status == decodeInvalid {
					groupValid = false
					continue
				}
				if status == decodeOK {
					varr.Index(kv.ivalue).Set(newVal)
				}
			}

			if !groupValid {
				return decodeInvalid
			}
			v.Set(varr)
			arrayOutcome = mergeOutcome(arrayOutcome, decodeOK)
		}
		return arrayOutcome

	case reflect.Map:
		var rd *recursiveData

		d.parseMapData()

		// no natural map support so skip directly to dm lookup
		if rd = d.findAlias(string(namespace)); rd == nil {
			return decodeAbsent
		}

		var existing bool
		var kv key
		var mp reflect.Value
		var mk reflect.Value

		typ := v.Type()

		if v.IsNil() {
			mp = reflect.MakeMap(typ)
		} else {
			existing = true
			mp = v
		}

		mapOutcome := decodeAbsent
		landed := false

		for i := 0; i < len(rd.keys); i++ {
			newVal := reflect.New(typ.Elem()).Elem()
			mk = reflect.New(typ.Key()).Elem()
			kv = rd.keys[i]

			if err := d.getMapKey(kv.value, mk, namespace); err != nil {
				d.setError(namespace, err)
				mapOutcome = decodeInvalid
				continue
			}

			status := d.setFieldByType(newVal, append(namespace, kv.searchValue...), 0)
			if status == decodeInvalid {
				mapOutcome = decodeInvalid
				continue
			}
			if status == decodeOK {
				mp.SetMapIndex(mk, newVal)
				landed = true
				if mapOutcome != decodeInvalid {
					mapOutcome = decodeOK
				}
			}
		}

		if existing {
			// The map is the caller's own value; entries were written directly.
			return mapOutcome
		}
		if !landed {
			// No entry was accepted (e.g. every map key was invalid); keep nil.
			return mapOutcome
		}

		v.Set(mp)
		return mapOutcome

	case reflect.Struct:
		typ := v.Type()

		// if we get here then no custom time function declared so use RFC3339 by default
		if typ == timeType {

			if !ok || idx >= len(arr) || len(arr[idx]) == 0 {
				return decodeAbsent
			}

			t, err := time.Parse(time.RFC3339, arr[idx])
			if err != nil {
				d.setError(namespace, err)
				return decodeInvalid
			}

			v.Set(reflect.ValueOf(t))
			return decodeOK
		}

		d.parseMapData()

		// we must be recursing infinitly...but that's ok we caught it on the very first overun.
		if len(namespace) > d.maxKeyLen {
			return decodeAbsent
		}

		return d.traverseStruct(v, typ, namespace, idx)
	}
	return decodeAbsent
}

func (d *decoder) getMapKey(key string, current reflect.Value, namespace []byte) (err error) {

	v, kind := ExtractType(current)

	if d.d.customTypeFuncs != nil {
		if cf, ok := d.d.customTypeFuncs[v.Type()]; ok {

			val, er := cf([]string{key})
			if er != nil {
				err = er
				return
			}

			v.Set(reflect.ValueOf(val))
			return
		}
	}

	switch kind {
	case reflect.Interface:
		// If interface would have been set on the struct before decoding,
		// say to a struct value we would not get here but kind would be struct.
		v.Set(reflect.ValueOf(key))
		return
	case reflect.Pointer:
		newVal := reflect.New(v.Type().Elem())
		if err = d.getMapKey(key, newVal.Elem(), namespace); err == nil {
			v.Set(newVal)
		}

	case reflect.String:
		v.SetString(key)

	case reflect.Uint, reflect.Uint64:

		u64, e := strconv.ParseUint(key, 10, 64)
		if e != nil {
			err = fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetUint(u64)

	case reflect.Uint8:

		u64, e := strconv.ParseUint(key, 10, 8)
		if e != nil {
			err = fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetUint(u64)

	case reflect.Uint16:

		u64, e := strconv.ParseUint(key, 10, 16)
		if e != nil {
			err = fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetUint(u64)

	case reflect.Uint32:

		u64, e := strconv.ParseUint(key, 10, 32)
		if e != nil {
			err = fmt.Errorf("invalid unsigned integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetUint(u64)

	case reflect.Int, reflect.Int64:

		i64, e := strconv.ParseInt(key, 10, 64)
		if e != nil {
			err = fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetInt(i64)

	case reflect.Int8:

		i64, e := strconv.ParseInt(key, 10, 8)
		if e != nil {
			err = fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetInt(i64)

	case reflect.Int16:

		i64, e := strconv.ParseInt(key, 10, 16)
		if e != nil {
			err = fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetInt(i64)

	case reflect.Int32:

		i64, e := strconv.ParseInt(key, 10, 32)
		if e != nil {
			err = fmt.Errorf("invalid integer value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetInt(i64)

	case reflect.Float32:

		f, e := strconv.ParseFloat(key, 32)
		if e != nil {
			err = fmt.Errorf("invalid float value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetFloat(f)

	case reflect.Float64:

		f, e := strconv.ParseFloat(key, 64)
		if e != nil {
			err = fmt.Errorf("invalid float value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetFloat(f)

	case reflect.Bool:

		b, e := parseBool(key)
		if e != nil {
			err = fmt.Errorf("invalid boolean value '%s' type '%v' namespace '%s'", key, v.Type(), string(namespace))
			return
		}

		v.SetBool(b)

	default:
		err = fmt.Errorf("unsupported map key '%s', type '%v' namespace '%s'", key, v.Type(), string(namespace))
	}

	return
}
