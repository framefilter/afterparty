package esphomeapi

// Kleiner Protobuf-Kodierer für die Nachrichten der ESPHome-API (proto3, nur die Typen, die api.proto nutzt). Die
// Felder stehen als Struct-Tags an den Nachrichten: `pb:"<Nummer>"`, mit ",fixed" für fixed32 und ",packed" für
// gepackte Zahlenlisten. bool, uint32, int32 und Aufzählungen sind varint, float32 ist fixed32, string und []byte sind
// längenbegrenzt, eingebettete Nachrichten (Struct oder Zeiger darauf) ebenso; Listen von Strings und Nachrichten
// stehen je Element einzeln da. Unbekannte Felder werden übersprungen, alles ist gegen kaputte Eingaben abgesichert.

import (
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

var errPB = errors.New("protobuf: invalid message")

const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

type fieldInfo struct {
	num    int
	idx    int
	fixed  bool
	packed bool
}

var fieldCache sync.Map // reflect.Type -> []fieldInfo

func fields(t reflect.Type) []fieldInfo {
	if f, ok := fieldCache.Load(t); ok {
		return f.([]fieldInfo)
	}
	var out []fieldInfo
	for i := range t.NumField() {
		tag := t.Field(i).Tag.Get("pb")
		if tag == "" {
			continue
		}
		parts := strings.Split(tag, ",")
		n, err := strconv.Atoi(parts[0])
		if err != nil || n <= 0 {
			panic("esphomeapi: invalid pb tag on " + t.Name() + "." + t.Field(i).Name)
		}
		fi := fieldInfo{num: n, idx: i}
		for _, p := range parts[1:] {
			fi.fixed = fi.fixed || p == "fixed"
			fi.packed = fi.packed || p == "packed"
		}
		out = append(out, fi)
	}
	fieldCache.Store(t, out)
	return out
}

// Marshal kodiert eine Nachricht (Struct oder Zeiger auf Struct).
func Marshal(m any) []byte {
	v := reflect.Indirect(reflect.ValueOf(m))
	return appendStruct(nil, v)
}

func appendStruct(b []byte, v reflect.Value) []byte {
	for _, f := range fields(v.Type()) {
		b = appendField(b, f, v.Field(f.idx))
	}
	return b
}

func appendTag(b []byte, num, wire int) []byte {
	return binary.AppendUvarint(b, uint64(num)<<3|uint64(wire))
}

func appendField(b []byte, f fieldInfo, v reflect.Value) []byte {
	switch v.Kind() {
	case reflect.Bool, reflect.Uint32, reflect.Int32, reflect.Float32:
		return appendScalar(b, f, v)
	case reflect.String:
		if v.Len() > 0 {
			b = appendBytes(appendTag(b, f.num, wireBytes), []byte(v.String()))
		}
	case reflect.Struct:
		b = appendBytes(appendTag(b, f.num, wireBytes), appendStruct(nil, v))
	case reflect.Pointer:
		if !v.IsNil() {
			b = appendBytes(appendTag(b, f.num, wireBytes), appendStruct(nil, v.Elem()))
		}
	case reflect.Slice:
		b = appendSlice(b, f, v)
	}
	return b
}

// appendScalar: Zahlen und Wahrheitswerte; Nullwerte entfallen wie in proto3.
func appendScalar(b []byte, f fieldInfo, v reflect.Value) []byte {
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			b = append(appendTag(b, f.num, wireVarint), 1)
		}
	case reflect.Uint32:
		if v.Uint() != 0 && f.fixed {
			b = binary.LittleEndian.AppendUint32(appendTag(b, f.num, wireFixed32), uint32(v.Uint()))
		} else if v.Uint() != 0 {
			b = binary.AppendUvarint(appendTag(b, f.num, wireVarint), v.Uint())
		}
	case reflect.Int32:
		if v.Int() != 0 {
			b = binary.AppendUvarint(appendTag(b, f.num, wireVarint), uint64(v.Int()))
		}
	case reflect.Float32:
		if x := float32(v.Float()); x != 0 || math.Signbit(float64(x)) {
			b = binary.LittleEndian.AppendUint32(appendTag(b, f.num, wireFixed32), math.Float32bits(x))
		}
	}
	return b
}

func appendBytes(b, p []byte) []byte {
	return append(binary.AppendUvarint(b, uint64(len(p))), p...)
}

func appendSlice(b []byte, f fieldInfo, v reflect.Value) []byte {
	if v.Len() == 0 {
		return b
	}
	switch v.Type().Elem().Kind() {
	case reflect.Uint8:
		return appendBytes(appendTag(b, f.num, wireBytes), v.Bytes())
	case reflect.Uint32, reflect.Int32:
		var p []byte
		for i := range v.Len() {
			e := v.Index(i)
			if e.Kind() == reflect.Int32 {
				p = binary.AppendUvarint(p, uint64(e.Int()))
			} else {
				p = binary.AppendUvarint(p, e.Uint())
			}
		}
		return appendBytes(appendTag(b, f.num, wireBytes), p)
	}
	for i := range v.Len() {
		e := v.Index(i)
		if e.Kind() == reflect.String {
			b = appendBytes(appendTag(b, f.num, wireBytes), []byte(e.String()))
		} else {
			b = appendBytes(appendTag(b, f.num, wireBytes), appendStruct(nil, reflect.Indirect(e)))
		}
	}
	return b
}

// Unmarshal dekodiert b in die Nachricht m (Zeiger auf Struct).
func Unmarshal(b []byte, m any) error {
	v := reflect.ValueOf(m).Elem()
	v.SetZero() // wie proto.Unmarshal: fehlende Felder sind Standardwerte, nicht Reste einer früheren Nachricht
	return decodeStruct(b, v, 0)
}

const maxDepth = 8

func decodeStruct(b []byte, v reflect.Value, depth int) error {
	if depth > maxDepth {
		return errPB
	}
	fs := fields(v.Type())
	for len(b) > 0 {
		key, n := binary.Uvarint(b)
		if n <= 0 || key>>3 == 0 || key>>3 > math.MaxInt32 {
			return errPB
		}
		b = b[n:]
		num, wire := int(key>>3), int(key&7)
		val, rest, err := splitValue(b, wire)
		if err != nil {
			return err
		}
		b = rest
		for _, f := range fs {
			if f.num == num {
				if err := setField(v.Field(f.idx), wire, val, depth); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}

// splitValue trennt den Wert eines Felds ab: bei varint und fixed die Bytes des Werts, bei bytes der Inhalt.
func splitValue(b []byte, wire int) (val, rest []byte, err error) {
	switch wire {
	case wireVarint:
		_, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, nil, errPB
		}
		return b[:n], b[n:], nil
	case wireFixed64:
		if len(b) < 8 {
			return nil, nil, errPB
		}
		return b[:8], b[8:], nil
	case wireFixed32:
		if len(b) < 4 {
			return nil, nil, errPB
		}
		return b[:4], b[4:], nil
	case wireBytes:
		l, n := binary.Uvarint(b)
		if n <= 0 || l > uint64(len(b)-n) {
			return nil, nil, errPB
		}
		return b[n : n+int(l)], b[n+int(l):], nil
	}
	return nil, nil, errPB
}

func scalar(wire int, val []byte) (uint64, bool) {
	switch wire {
	case wireVarint:
		x, _ := binary.Uvarint(val)
		return x, true
	case wireFixed32:
		return uint64(binary.LittleEndian.Uint32(val)), true
	}
	return 0, false
}

func setField(f reflect.Value, wire int, val []byte, depth int) error {
	switch f.Kind() {
	case reflect.Bool, reflect.Uint32, reflect.Int32, reflect.Float32:
		x, ok := scalar(wire, val)
		if !ok {
			return errPB
		}
		setScalar(f, x)
	case reflect.String:
		if wire != wireBytes {
			return errPB
		}
		f.SetString(string(val))
	case reflect.Struct:
		if wire != wireBytes {
			return errPB
		}
		return decodeStruct(val, f, depth+1)
	case reflect.Pointer:
		if wire != wireBytes {
			return errPB
		}
		if f.IsNil() {
			f.Set(reflect.New(f.Type().Elem()))
		}
		return decodeStruct(val, f.Elem(), depth+1)
	case reflect.Slice:
		return setSlice(f, wire, val, depth)
	}
	return nil
}

func setScalar(f reflect.Value, x uint64) {
	switch f.Kind() {
	case reflect.Bool:
		f.SetBool(x != 0)
	case reflect.Uint32:
		f.SetUint(uint64(uint32(x)))
	case reflect.Int32:
		f.SetInt(int64(int32(x)))
	case reflect.Float32:
		f.SetFloat(float64(math.Float32frombits(uint32(x))))
	}
}

const maxRepeated = 1024

func setSlice(f reflect.Value, wire int, val []byte, depth int) error {
	et := f.Type().Elem()
	if et.Kind() == reflect.Uint8 {
		if wire != wireBytes {
			return errPB
		}
		f.SetBytes(append([]byte(nil), val...))
		return nil
	}
	if f.Len() >= maxRepeated {
		return errPB
	}
	if et.Kind() == reflect.Uint32 || et.Kind() == reflect.Int32 {
		if wire != wireBytes { // einzeln statt gepackt
			x, ok := scalar(wire, val)
			if !ok {
				return errPB
			}
			e := reflect.New(et).Elem()
			setScalar(e, x)
			f.Set(reflect.Append(f, e))
			return nil
		}
		for len(val) > 0 {
			x, n := binary.Uvarint(val)
			if n <= 0 || f.Len() >= maxRepeated {
				return errPB
			}
			val = val[n:]
			e := reflect.New(et).Elem()
			setScalar(e, x)
			f.Set(reflect.Append(f, e))
		}
		return nil
	}
	if wire != wireBytes {
		return errPB
	}
	e := reflect.New(et).Elem()
	if err := setField(e, wire, val, depth); err != nil {
		return err
	}
	f.Set(reflect.Append(f, e))
	return nil
}
