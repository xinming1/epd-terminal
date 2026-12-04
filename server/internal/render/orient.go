package render

import (
	"encoding/binary"
	"image"
)

// ExifOrientation 读取 JPEG 的 EXIF 方向（tag 0x0112，取值 1..8）。
// 非 JPEG、没有 Exif 或解析不了时返回 1（正常方向）。仅解析 APP1 里的 IFD0，不依赖第三方库。
func ExifOrientation(data []byte) int {
	// JPEG SOI
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			return 1
		}
		marker := data[pos+1]
		if marker == 0xFF { // 填充字节
			pos++
			continue
		}
		// 无长度的标记
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2
			continue
		}
		// SOS / EOI 之后是图像数据，不会再有 Exif
		if marker == 0xDA || marker == 0xD9 {
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 {
			seg := data[pos+4 : pos+2+segLen]
			if len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
				return tiffOrientation(seg[6:])
			}
		}
		pos += 2 + segLen
	}
	return 1
}

// tiffOrientation 在 TIFF 结构（Exif 内容）的 IFD0 中查找 Orientation。
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(t[2:4]) != 42 {
		return 1
	}
	ifd := int(bo.Uint32(t[4:8]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[ifd : ifd+2]))
	for i := 0; i < n; i++ {
		e := ifd + 2 + i*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:e+2]) != 0x0112 {
			continue
		}
		// type 必须是 SHORT(3)，值存放在 value 字段前 2 字节
		if bo.Uint16(t[e+2:e+4]) != 3 {
			return 1
		}
		if v := int(bo.Uint16(t[e+8 : e+10])); v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}

// ApplyOrientation 按 EXIF 方向把图像校正为正常朝向。
//
//	1 正常      2 水平镜像   3 旋转 180   4 垂直镜像
//	5 转置      6 顺时针 90  7 反转置     8 顺时针 270
func ApplyOrientation(img image.Image, o int) image.Image {
	switch o {
	case 2:
		return Flip(img, true, false)
	case 3:
		return Rotate(img, 180)
	case 4:
		return Flip(img, false, true)
	case 5: // (x,y) -> (y,x)
		return Flip(Rotate90(img), true, false)
	case 6:
		return Rotate90(img)
	case 7: // (x,y) -> (h-1-y, w-1-x)
		return Flip(Rotate90(img), false, true)
	case 8:
		return Rotate(img, 270)
	default:
		return img
	}
}
