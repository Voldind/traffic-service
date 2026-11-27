// Package binary реализует бинарное файловое хранилище с контролем целостности SHA-256
// и атомарной записью на диск.
package binary

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"fmt"

	"traffic-coursework/internal/domain"
)

const (
	// FormatVersion — текущая версия бинарного формата файлов.
	FormatVersion uint16 = 1

	magicSize      = 4
	versionSize    = 2
	payloadLenSize = 8
	checksumSize   = sha256.Size

	// HeaderSize — фиксированный размер заголовка бинарного файла (46 байт).
	HeaderSize = magicSize + versionSize + payloadLenSize + checksumSize
)

var fileMagic = [magicSize]byte{'T', 'R', 'F', 'C'}

// Marshal сериализует срез записей в бинарный формат с заголовком и контрольной суммой SHA-256.
func Marshal[T any](items []T) ([]byte, error) {
	if items == nil {
		items = []T{}
	}

	var payloadBuf bytes.Buffer
	if err := gob.NewEncoder(&payloadBuf).Encode(items); err != nil {
		return nil, fmt.Errorf("encode gob payload: %w", err)
	}

	payload := payloadBuf.Bytes()
	checksum := sha256.Sum256(payload)

	out := make([]byte, HeaderSize+len(payload))
	copy(out[0:4], fileMagic[:])
	binary.BigEndian.PutUint16(out[4:6], FormatVersion)
	binary.BigEndian.PutUint64(out[6:14], uint64(len(payload)))
	copy(out[14:HeaderSize], checksum[:])
	copy(out[HeaderSize:], payload)

	return out, nil
}

// Unmarshal проверяет заголовок и SHA-256 бинарных данных, после чего декодирует срез записей.
func Unmarshal[T any](data []byte) ([]T, error) {
	if len(data) < HeaderSize {
		return nil, fmt.Errorf("%w: file too short (%d bytes)", domain.ErrCorruptedFile, len(data))
	}

	if !bytes.Equal(data[0:4], fileMagic[:]) {
		return nil, fmt.Errorf("%w: invalid magic bytes", domain.ErrCorruptedFile)
	}

	version := binary.BigEndian.Uint16(data[4:6])
	if version != FormatVersion {
		return nil, fmt.Errorf("%w: unsupported format version %d", domain.ErrCorruptedFile, version)
	}

	payloadLen := binary.BigEndian.Uint64(data[6:14])
	payload := data[HeaderSize:]
	if uint64(len(payload)) != payloadLen {
		return nil, fmt.Errorf(
			"%w: payload length mismatch (header=%d, actual=%d)",
			domain.ErrCorruptedFile,
			payloadLen,
			len(payload),
		)
	}

	var expectedHash [checksumSize]byte
	copy(expectedHash[:], data[14:HeaderSize])

	actualHash := sha256.Sum256(payload)
	if actualHash != expectedHash {
		return nil, fmt.Errorf("%w: SHA-256 checksum mismatch", domain.ErrCorruptedFile)
	}

	var items []T
	if err := gob.NewDecoder(bytes.NewReader(payload)).Decode(&items); err != nil {
		return nil, fmt.Errorf("%w: decode gob payload: %w", domain.ErrCorruptedFile, err)
	}

	if items == nil {
		items = []T{}
	}

	return items, nil
}
