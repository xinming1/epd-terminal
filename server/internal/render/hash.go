package render

import (
	"crypto/md5"
	"encoding/hex"
	"io"
)

// MD5Hex 计算字节内容的 MD5 十六进制（小写）。
// 用于图片内容幂等去重（T01 契约 §7）与下载 ETag。
func MD5Hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

// MD5Reader 计算 reader 内容的 MD5（流式，适用于大文件）。
func MD5Reader(r io.Reader) (string, error) {
	h := md5.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BitmapBytes 拼接双平面为单字节流（黑平面在前，红平面在后）。
// 顺序与契约一致：黑/白平面 + 红/白平面。
func (b *Bitmap) BitmapBytes() []byte {
	out := make([]byte, 0, len(b.Black)+len(b.Red))
	out = append(out, b.Black...)
	out = append(out, b.Red...)
	return out
}
