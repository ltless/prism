package media

import (
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"io"
)

// plaintextSize derives the plaintext byte length of an envelope of the given
// encrypted size. EncryptToFile writes full-size chunks except possibly the
// final one, so the chunk count and plaintext length are deterministic:
// N = ceil(payload / chunkRecordSize), plaintext = payload - N*chunkOverhead.
// Returns -1 when encryptedSize is smaller than the envelope header.
func plaintextSize(encryptedSize int64) int64 {
	if encryptedSize < headerSize {
		return -1
	}
	payload := encryptedSize - headerSize
	if payload == 0 {
		return 0
	}
	chunks := (payload + chunkRecordSize - 1) / chunkRecordSize
	return payload - chunks*chunkOverhead
}

// DecryptStream is an authenticated, random-access view of an encrypted media
// file. NewDecryptStream validates the envelope header and unwraps the file
// key up front, so callers can set response headers/status before streaming;
// every chunk is authenticated (GCM) before its plaintext is written.
type DecryptStream struct {
	src  io.ReadSeeker
	gcm  cipher.AEAD
	size int64
}

// NewDecryptStream opens an authenticated decrypting view over src.
func (mk *MasterKey) NewDecryptStream(src io.ReadSeeker) (*DecryptStream, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek header: %w", err)
	}
	gcm, err := mk.openHeader(src)
	if err != nil {
		return nil, err
	}
	encSize, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("seek end: %w", err)
	}
	size := plaintextSize(encSize)
	if size < 0 {
		return nil, fmt.Errorf("encrypted file too small (%d bytes)", encSize)
	}
	return &DecryptStream{src: src, gcm: gcm, size: size}, nil
}

// Size returns the plaintext byte length of the file.
func (d *DecryptStream) Size() int64 { return d.size }

// WriteAll streams the entire plaintext to dst.
func (d *DecryptStream) WriteAll(dst io.Writer) error {
	if d.size == 0 {
		return nil
	}
	return d.WriteRange(dst, 0, d.size-1)
}

// WriteRange decrypts and writes plaintext bytes [start, end] (inclusive) to
// dst. Only chunks overlapping the range are read and decrypted; each chunk
// is authenticated before its bytes are written, so a corrupted chunk never
// emits unauthenticated plaintext.
func (d *DecryptStream) WriteRange(dst io.Writer, start, end int64) error {
	if start < 0 || end < start || end >= d.size {
		return fmt.Errorf("range %d-%d out of bounds (size %d)", start, end, d.size)
	}
	firstChunk := start / chunkSize
	lastChunk := end / chunkSize
	for i := firstChunk; i <= lastChunk; i++ {
		plain, err := d.readChunk(i)
		if err != nil {
			return err
		}
		chunkStart := i * chunkSize
		from := int64(0)
		if start > chunkStart {
			from = start - chunkStart
		}
		to := int64(len(plain))
		if end+1-chunkStart < to {
			to = end + 1 - chunkStart
		}
		if from < to {
			if _, err := dst.Write(plain[from:to]); err != nil {
				return err
			}
		}
	}
	return nil
}

// readChunk seeks to chunk index and returns its authenticated plaintext.
func (d *DecryptStream) readChunk(index int64) ([]byte, error) {
	offset := int64(headerSize) + index*chunkRecordSize
	if _, err := d.src.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek chunk %d: %w", index, err)
	}
	lenBuf := make([]byte, 4)
	if _, err := io.ReadFull(d.src, lenBuf); err != nil {
		return nil, fmt.Errorf("read chunk length: %w", err)
	}
	n := binary.BigEndian.Uint32(lenBuf)
	if n == 0 || n > chunkSize {
		return nil, fmt.Errorf("invalid chunk length %d (max %d)", n, chunkSize)
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(d.src, nonce); err != nil {
		return nil, fmt.Errorf("read chunk nonce: %w", err)
	}
	ciphertext := make([]byte, int(n)+gcmTagSize)
	if _, err := io.ReadFull(d.src, ciphertext); err != nil {
		return nil, fmt.Errorf("read chunk data: %w", err)
	}
	plain, err := d.gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("chunk %d failed authentication (corrupted or tampered): %w", index, err)
	}
	return plain, nil
}
