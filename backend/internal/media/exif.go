package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"time"
)

// parseJPEGEXIFReader scans JPEG marker segments from r looking for an APP1
// Exif payload, without buffering the image scan data.
func parseJPEGEXIFReader(r io.ReadSeeker) (map[string]interface{}, *int64) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, nil
	}
	var soi [2]byte
	if _, err := io.ReadFull(r, soi[:]); err != nil || soi[0] != 0xFF || soi[1] != 0xD8 {
		return nil, nil
	}
	for {
		var markerBuf [2]byte
		if _, err := io.ReadFull(r, markerBuf[:]); err != nil {
			return nil, nil
		}
		if markerBuf[0] != 0xFF {
			return nil, nil
		}
		marker := markerBuf[1]
		for marker == 0xFF {
			if _, err := io.ReadFull(r, markerBuf[1:]); err != nil {
				return nil, nil
			}
			marker = markerBuf[1]
		}
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if marker == 0xD9 || marker == 0xDA {
			return nil, nil
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			return nil, nil
		}
		length := int(binary.BigEndian.Uint16(lenBuf[:]))
		if length < 2 {
			return nil, nil
		}
		payloadLen := length - 2
		if marker == 0xE1 {
			payload := make([]byte, payloadLen)
			if _, err := io.ReadFull(r, payload); err != nil {
				return nil, nil
			}
			if len(payload) >= 6 && string(payload[:4]) == "Exif" && payload[4] == 0 && payload[5] == 0 {
				return parseTIFF(payload[6:])
			}
		} else if _, err := io.CopyN(io.Discard, r, int64(payloadLen)); err != nil {
			return nil, nil
		}
	}
}

func parseTIFF(data []byte) (map[string]interface{}, *int64) {
	if len(data) < 8 {
		return nil, nil
	}

	var bo binary.ByteOrder
	if data[0] == 'I' && data[1] == 'I' {
		bo = binary.LittleEndian
	} else if data[0] == 'M' && data[1] == 'M' {
		bo = binary.BigEndian
	} else {
		return nil, nil
	}

	tiffMagic := bo.Uint16(data[2:4])
	if tiffMagic != 42 {
		return nil, nil
	}

	ifdOffset := int(bo.Uint32(data[4:8]))
	if ifdOffset < 8 || ifdOffset >= len(data) {
		return nil, nil
	}

	exif := make(map[string]interface{})
	var capturedAt *int64

	//lint:ignore S1021 recursive closure needs the declaration before assignment
	var parseIFD func(offset int) int
	parseIFD = func(offset int) int {
		if offset+2 > len(data) {
			return 0
		}
		count := int(bo.Uint16(data[offset : offset+2]))
		offset += 2

		var exifIFDOffset, gpsIFDOffset int

		for i := 0; i < count && offset+12 <= len(data); i++ {
			tag := bo.Uint16(data[offset : offset+2])
			typ := bo.Uint16(data[offset+2 : offset+4])
			valOffset := offset + 8

			rawVal := readEXIFValue(data, bo, typ, valOffset)

			switch tag {
			case 0x010F:
				if s, ok := rawVal.(string); ok {
					exif["make"] = s
				}
			case 0x0110:
				if s, ok := rawVal.(string); ok {
					exif["model"] = s
				}
			case 0x0112:
				if n, ok := rawVal.(int); ok && n >= 1 && n <= 8 {
					exif["orientation"] = n
				}
			case 0x0131:
				if s, ok := rawVal.(string); ok {
					exif["software"] = s
				}
			case 0x8769:
				if n, ok := rawVal.(int); ok {
					exifIFDOffset = n
				}
			case 0x8825:
				if n, ok := rawVal.(int); ok {
					gpsIFDOffset = n
				}
			case 0x0132:
				if s, ok := rawVal.(string); ok {
					if t, err := time.Parse("2006:01:02 15:04:05", s); err == nil {
						unix := t.Unix()
						capturedAt = &unix
					}
				}
			case 0x9003:
				if s, ok := rawVal.(string); ok {
					if capturedAt == nil {
						if t, err := time.Parse("2006:01:02 15:04:05", s); err == nil {
							unix := t.Unix()
							capturedAt = &unix
						}
					}
				}
			}

			offset += 12
		}

		if exifIFDOffset > 0 && exifIFDOffset < len(data) {
			parseExifIFD(data, bo, exifIFDOffset, exif)
		}
		if gpsIFDOffset > 0 && gpsIFDOffset < len(data) {
			parseGPSIFD(data, bo, gpsIFDOffset, exif)
		}

		if offset+4 <= len(data) {
			return int(bo.Uint32(data[offset : offset+4]))
		}
		return 0
	}

	// Cap the IFD chain: real TIFFs have a handful of IFDs, but crafted EXIF
	// can make offsets point backwards (A→B→A) and loop forever. 4 IFDs is
	// the legal maximum structure (IFD0 → Exif → GPS → Interop + IFD1).
	nextIFD := parseIFD(ifdOffset)
	for hops := 0; nextIFD > 0 && nextIFD < len(data) && hops < 4; hops++ {
		nextIFD = parseIFD(nextIFD)
	}

	return exif, capturedAt
}

func parseExifIFD(data []byte, bo binary.ByteOrder, offset int, exif map[string]interface{}) {
	if offset+2 > len(data) {
		return
	}
	count := int(bo.Uint16(data[offset : offset+2]))
	offset += 2

	for i := 0; i < count && offset+12 <= len(data); i++ {
		tag := bo.Uint16(data[offset : offset+2])
		typ := bo.Uint16(data[offset+2 : offset+4])
		valOffset := offset + 8

		rawVal := readEXIFValue(data, bo, typ, valOffset)

		switch tag {
		case 0x829A:
			if f, ok := rawVal.(float64); ok {
				exif["exposure"] = f
			}
		case 0x829D:
			if f, ok := rawVal.(float64); ok {
				exif["f_number"] = f
			}
		case 0x8827:
			if n, ok := rawVal.(int); ok {
				exif["iso"] = n
			}
		case 0x920A:
			if f, ok := rawVal.(float64); ok {
				exif["focal_length"] = f
			}
		case 0xA433:
			if s, ok := rawVal.(string); ok {
				exif["lens"] = s
			}
		case 0x9209:
			if f, ok := rawVal.(float64); ok {
				exif["flash"] = f
			}
		case 0xA403:
			if n, ok := rawVal.(int); ok {
				exif["white_balance"] = n
			}
		case 0x9207:
			if n, ok := rawVal.(int); ok {
				exif["metering_mode"] = n
			}
		case 0x8822:
			if n, ok := rawVal.(int); ok {
				exif["exposure_program"] = n
			}
		case 0xA001:
			if n, ok := rawVal.(int); ok {
				exif["color_space"] = n
			}
		}

		offset += 12
	}
}

func parseGPSIFD(data []byte, bo binary.ByteOrder, offset int, exif map[string]interface{}) {
	if offset+2 > len(data) {
		return
	}
	count := int(bo.Uint16(data[offset : offset+2]))
	offset += 2

	var latRef, lngRef string
	var latRational, lngRational [3]float64
	hasLat, hasLng := false, false

	for i := 0; i < count && offset+12 <= len(data); i++ {
		tag := bo.Uint16(data[offset : offset+2])
		typ := bo.Uint16(data[offset+2 : offset+4])
		valOffset := offset + 8

		switch tag {
		case 0x0001:
			if v, ok := readEXIFValue(data, bo, typ, valOffset).(string); ok {
				latRef = v
			}
		case 0x0002:
			if v, ok := readGPSRationals(data, bo, typ, valOffset); ok {
				latRational = v
				hasLat = true
			}
		case 0x0003:
			if v, ok := readEXIFValue(data, bo, typ, valOffset).(string); ok {
				lngRef = v
			}
		case 0x0004:
			if v, ok := readGPSRationals(data, bo, typ, valOffset); ok {
				lngRational = v
				hasLng = true
			}
		}

		offset += 12
	}

	if hasLat && hasLng {
		lat := gpsRationalToDeg(latRational)
		lng := gpsRationalToDeg(lngRational)
		if latRef == "S" {
			lat = -lat
		}
		if lngRef == "W" {
			lng = -lng
		}
		exif["lat"] = lat
		exif["lng"] = lng
	}
}

func readGPSRationals(data []byte, bo binary.ByteOrder, typ uint16, offset int) ([3]float64, bool) {
	if typ != 5 && typ != 10 {
		return [3]float64{}, false
	}

	var ptr int
	if offset+4 <= len(data) {
		ptr = int(bo.Uint32(data[offset : offset+4]))
	} else {
		return [3]float64{}, false
	}

	var result [3]float64
	for i := 0; i < 3 && ptr+8 <= len(data); i++ {
		num := int32(bo.Uint32(data[ptr : ptr+4]))
		den := int32(bo.Uint32(data[ptr+4 : ptr+8]))
		if den != 0 {
			result[i] = float64(num) / float64(den)
		}
		ptr += 8
	}
	return result, true
}

func gpsRationalToDeg(r [3]float64) float64 {
	return r[0] + r[1]/60.0 + r[2]/3600.0
}

func readEXIFValue(data []byte, bo binary.ByteOrder, typ uint16, offset int) interface{} {
	var count uint32
	if offset+4 <= len(data) {
		count = bo.Uint32(data[offset : offset+4])
	} else {
		return nil
	}

	switch typ {
	case 2:
		if offset+4 <= len(data) && int(count) <= len(data)-int(bo.Uint32(data[offset:offset+4])) {
			ptr := int(bo.Uint32(data[offset : offset+4]))
			end := ptr + int(count)
			if count > 4 {
				if end > len(data) {
					end = len(data)
				}
				// EXIF ASCII strings are null-terminated. Stop at the first
				// null byte instead of reading the full count — some cameras
				// (INFINIX, OPPO) set count larger than the actual string,
				// causing adjacent EXIF fields and binary garbage to leak in.
				raw := data[ptr:end]
				if idx := bytes.IndexByte(raw, 0); idx >= 0 {
					raw = raw[:idx]
				}
				return string(raw)
			}
			raw := data[offset : offset+int(count)]
			if idx := bytes.IndexByte(raw, 0); idx >= 0 {
				raw = raw[:idx]
			}
			return string(raw)
		}
	case 3:
		return int(bo.Uint16(data[offset : offset+2]))
	case 4, 9:
		return int(bo.Uint32(data[offset : offset+4]))
	case 5, 10:
		if offset+4 <= len(data) {
			ptr := int(bo.Uint32(data[offset : offset+4]))
			if ptr+8 <= len(data) {
				num := int32(bo.Uint32(data[ptr : ptr+4]))
				den := int32(bo.Uint32(data[ptr+4 : ptr+8]))
				if den != 0 {
					return float64(num) / float64(den)
				}
			}
		}
	case 7:
		return nil
	}
	return nil
}
