package msgstore

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// segmentFile represents a single .bin segment file on disk.
type segmentFile struct {
	path   string
	minSeq uint64
	maxSeq uint64 // 0 means pending (open) segment
	info   SegmentInfo
}

// isPending returns true if this is a pending (not yet finalized) segment.
func (s *segmentFile) isPending() bool {
	return s.maxSeq == 0
}

// openOrCreatePending initialises the pending segment file via the pool.
// If the file does not exist it is created and the segment header is written.
// For existing files, trailing corrupt or incomplete data is truncated
// (crash recovery) before returning.
// No raw *os.File is returned – all subsequent I/O goes through the pool.
func openOrCreatePending(pool *FilePool, dir string, minSeq uint64, maxMsgSize int64) (*segmentFile, error) {
	name := fmt.Sprintf("%d_.bin", minSeq)
	path := filepath.Join(dir, name)

	seg := &segmentFile{
		path:   path,
		minSeq: minSeq,
	}

	fi, statErr := os.Stat(path)
	if statErr != nil && !os.IsNotExist(statErr) {
		return nil, fmt.Errorf("msgstore: stat pending segment: %w", statErr)
	}

	if statErr != nil || fi.Size() == 0 {
		// new file – write header via pool (WriteAt creates the file)
		header := marshalSegHeader()
		if _, err := pool.WriteAt(path, header, 0); err != nil {
			return nil, fmt.Errorf("msgstore: write segment header: %w", err)
		}
		seg.info.ByteSize = segHeaderSize
	} else {
		// existing file – validate header
		hdr := make([]byte, segHeaderSize)
		if _, err := pool.ReadAt(path, hdr, 0); err != nil {
			return nil, fmt.Errorf("msgstore: read segment header: %w", err)
		}
		if err := validateSegHeader(hdr); err != nil {
			return nil, err
		}

		// repair any trailing garbage from a crash / partial write
		validEnd, err := repairTailTruncation(pool, path, maxMsgSize)
		if err != nil {
			return nil, fmt.Errorf("msgstore: repair tail: %w", err)
		}
		seg.info.ByteSize = validEnd
	}

	return seg, nil
}

// finalize renames a pending segment to its finalized name with maxSeq.
// It renames through the pool, so that a concurrent reader can not put a handle
// of the old name back into the pool: such a handle would keep the space of a
// segment, which is removed later, and would take the writes to a new file of
// the same name.
func (s *segmentFile) finalize(pool *FilePool, maxSeq uint64) error {
	newName := fmt.Sprintf("%d_%d.bin", s.minSeq, maxSeq)
	newPath := filepath.Join(filepath.Dir(s.path), newName)

	if err := pool.Rename(s.path, newPath); err != nil {
		return fmt.Errorf("msgstore: finalize segment: %w", err)
	}

	s.path = newPath
	s.maxSeq = maxSeq
	return nil
}

// parseSegmentName parses "123_456.bin" or "123_.bin" into min/max seq IDs.
func parseSegmentName(name string) (minSeq, maxSeq uint64, pending bool, err error) {
	if !strings.HasSuffix(name, ".bin") {
		return 0, 0, false, fmt.Errorf("not a segment file: %s", name)
	}
	base := strings.TrimSuffix(name, ".bin")
	parts := strings.SplitN(base, "_", 2)
	if len(parts) != 2 {
		return 0, 0, false, fmt.Errorf("invalid segment name: %s", name)
	}

	minSeq, err = strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("invalid minSeq in %s: %w", name, err)
	}

	if parts[1] == "" {
		return minSeq, 0, true, nil
	}

	maxSeq, err = strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("invalid maxSeq in %s: %w", name, err)
	}

	return minSeq, maxSeq, false, nil
}

// listSegments returns all segment files in a directory, sorted by minSeq ascending.
func listSegments(dir string) ([]segmentFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var segments []segmentFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		minSeq, maxSeq, _, err := parseSegmentName(e.Name())
		if err != nil {
			slog.Warn("msgstore: skipping unrecognized file", "file", e.Name(), "err", err)
			continue
		}
		segments = append(segments, segmentFile{
			path:   filepath.Join(dir, e.Name()),
			minSeq: minSeq,
			maxSeq: maxSeq,
		})
	}

	sort.Slice(segments, func(i, j int) bool {
		return segments[i].minSeq < segments[j].minSeq
	})

	return segments, nil
}

// finalizedPath returns the path, to which a split has renamed the pending
// segment at path meanwhile, or "" if there is none.
func finalizedPath(path string) string {
	minSeq, _, pending, err := parseSegmentName(filepath.Base(path))
	if err != nil || !pending {
		return ""
	}

	segments, err := listSegments(filepath.Dir(path))
	if err != nil {
		return ""
	}

	for _, seg := range segments {
		if seg.minSeq == minSeq && !seg.isPending() {
			return seg.path
		}
	}
	return ""
}

// prePayloadSize is the frame overhead plus the fixed portion of the inner
// message before the variable-length payload:
// SyncMarker(8)+TotalLen(4) + SeqID(8)+Timestamp(8)+TraceID(16)+Encoding(1)+PayloadLen(4)+UncompressedLen(4) = 53.
const prePayloadSize = msgFrameOverhead + 8 + 8 + 16 + 1 + 4 + 4

// scanForNextSync searches for the next syncMarker in the file starting at
// offset. It reads in overlapping chunks to handle markers that span chunk
// boundaries. Returns the file offset where the sync marker starts, or -1 if
// none is found before EOF.
func scanForNextSync(readAt func(buf []byte, offset int64) error, offset int64, fileSize int64) (int64, error) {
	const chunkSize = 32 * 1024
	// overlap by len(syncMarker)-1 to catch markers at chunk boundaries
	buf := make([]byte, chunkSize+len(syncMarker)-1)

	for offset+int64(len(syncMarker)) <= fileSize {
		readSize := fileSize - offset
		if readSize > int64(len(buf)) {
			readSize = int64(len(buf))
		}
		if err := readAt(buf[:readSize], offset); err != nil {
			return -1, err
		}

		for i := 0; i <= int(readSize)-len(syncMarker); i++ {
			if [8]byte(buf[i:i+8]) == syncMarker {
				return offset + int64(i), nil
			}
		}

		// advance past this chunk, minus overlap
		offset += readSize - int64(len(syncMarker)-1)
	}
	return -1, nil
}

// readMessages iterates over all valid messages in a segment file, see
// [scanSegment]. A failed read ends the iteration with an error.
func readMessages(pool *FilePool, path string, maxMsgSize int64) iter.Seq2[Message, error] {
	return func(yield func(Message, error) bool) {
		err := scanSegment(pool, path, maxMsgSize, func(_ int64, msg Message) bool {
			return yield(msg, nil)
		})
		if err != nil {
			yield(Message{}, err)
		}
	}
}

// frameSize returns the size of a message in a segment file.
func frameSize(msg Message) int64 {
	return int64(msgFrameOverhead + msgFixedSize + len(msg.Payload))
}

// scanSegment calls visit with every valid message in a segment file, also a
// tombstone, and the offset at which its frame starts, until visit returns
// false. All I/O is performed through the FilePool via per-message ReadAt
// calls, so no additional file handles are opened or leaked.
//
// When a corrupt message is encountered (CRC mismatch, invalid sync marker,
// implausible lengths), the scan searches forward for the next valid sync
// marker and continues from there. This allows recovery from bitrot or
// partial corruption in the middle of a segment file. The length of a corrupt
// message is not trusted for that, since it may reach over valid messages.
//
// Truncated data at the end of the file is ignored (crash recovery). An error
// means that the file could not be read, thus that messages may be missing.
//
// A split, which finalizes the segment during the scan, renames its file. The
// scan follows it, so that the rest of the messages is not lost.
//
// Message.Payload is a zero-copy view into a shared read buffer. It is only
// valid until visit returns.
func scanSegment(pool *FilePool, path string, maxMsgSize int64, visit func(offset int64, msg Message) bool) error {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if finalized := finalizedPath(path); finalized != "" {
			path = finalized
			fi, err = os.Stat(path)
		}
	}
	if err != nil {
		return fmt.Errorf("msgstore: stat segment %s: %w", path, err)
	}

	fileSize := fi.Size()
	if fileSize < segHeaderSize {
		return fmt.Errorf("msgstore: segment too small: %s", path)
	}

	readAt := func(buf []byte, offset int64) error {
		_, err := pool.ReadAt(path, buf, offset)
		if errors.Is(err, fs.ErrNotExist) {
			if finalized := finalizedPath(path); finalized != "" {
				path = finalized
				_, err = pool.ReadAt(path, buf, offset)
			}
		}
		if err != nil {
			return fmt.Errorf("msgstore: read segment %s at %d: %w", path, offset, err)
		}
		return nil
	}

	// validate header
	hdr := make([]byte, segHeaderSize)
	if err := readAt(hdr, 0); err != nil {
		return err
	}
	if err := validateSegHeader(hdr); err != nil {
		return err
	}

	// reusable read buffer – grown as needed, never shrunk within one scan.
	// This eliminates per-message heap allocations completely.
	readBuf := make([]byte, 4096)

	offset := int64(segHeaderSize)
	for offset < fileSize {
		remaining := fileSize - offset

		// not enough room for the frame header and the fixed fields → tail truncation
		if remaining < int64(prePayloadSize) {
			slog.Warn("msgstore: truncated message header at EOF", "file", path, "offset", offset)
			return nil
		}

		// read frame header + fixed fields to determine total message size
		readBuf = readBuf[:prePayloadSize]
		if err := readAt(readBuf, offset); err != nil {
			return err
		}

		innerLen := int64(binary.BigEndian.Uint32(readBuf[8:12]))
		framedTotal := int64(msgFrameOverhead) + innerLen

		var msg Message
		var corrupt error
		switch {
		case [8]byte(readBuf[0:8]) != syncMarker:
			corrupt = ErrInvalidSyncMarker
		case innerLen < int64(msgFixedSize) || innerLen > maxMsgSize+int64(msgFixedSize):
			corrupt = fmt.Errorf("msgstore: implausible frame length %d", innerLen)
		case remaining < framedTotal:
			corrupt = ErrTruncated
		default:
			// grow readBuf if needed, preserving already-read header bytes
			if int64(cap(readBuf)) < framedTotal {
				newBuf := make([]byte, framedTotal)
				copy(newBuf, readBuf)
				readBuf = newBuf
			} else {
				readBuf = readBuf[:framedTotal]
			}

			// read remaining bytes after the pre-payload header
			if err := readAt(readBuf[prePayloadSize:], offset+int64(prePayloadSize)); err != nil {
				return err
			}

			// zero-copy unmarshal: msg.Payload is a view into readBuf
			msg, _, corrupt = UnmarshalMessageNoCopy(readBuf, maxMsgSize)
		}

		if corrupt != nil {
			slog.Warn("msgstore: corrupt message, scanning forward", "file", path, "offset", offset, "err", corrupt)
			next, err := scanForNextSync(readAt, offset+1, fileSize)
			if err != nil {
				return err
			}
			if next < 0 {
				return nil
			}
			offset = next
			continue
		}

		if !visit(offset, msg) {
			return nil
		}
		offset += framedTotal
	}

	return nil
}

// repairTailTruncation scans all messages in a segment file and truncates
// any trailing garbage after the last valid message. This handles crash
// recovery where a partial write left incomplete data at the end of the file.
// Returns the byte offset of the validated end (= new file size).
//
// Valid messages behind a corrupt one stay. Only the remains of a value, which
// a smaller Put has overwritten, count as garbage, also if they are complete
// messages: they are older than the message before them.
func repairTailTruncation(pool *FilePool, path string, maxMsgSize int64) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	fileSize := fi.Size()
	if fileSize <= segHeaderSize {
		return fileSize, nil
	}

	lastValidEnd := int64(segHeaderSize)
	var highest Seq
	err = scanSegment(pool, path, maxMsgSize, func(offset int64, msg Message) bool {
		if offset > lastValidEnd && msg.Seq < highest {
			return true
		}
		lastValidEnd = offset + frameSize(msg)
		highest = max(highest, msg.Seq)
		return true
	})
	if err != nil {
		// where the messages end is unknown, hence nothing is cut
		return 0, err
	}

	if lastValidEnd < fileSize {
		slog.Warn("msgstore: truncating corrupt/incomplete tail",
			"file", path, "validEnd", lastValidEnd, "fileSize", fileSize)
		pool.Evict(path)
		if err := os.Truncate(path, lastValidEnd); err != nil {
			return 0, fmt.Errorf("msgstore: truncate: %w", err)
		}
	}

	return lastValidEnd, nil
}

// highestSeq returns the highest sequence ID of the messages in a segment
// file, 0 if it has none. A file, which is no segment, is reported to the log
// and has none, but a file, which can not be read, is an error, because its
// numbers are unknown.
func highestSeq(pool *FilePool, path string, maxMsgSize int64) (uint64, error) {
	var highest Seq
	err := scanSegment(pool, path, maxMsgSize, func(_ int64, msg Message) bool {
		highest = max(highest, msg.Seq)
		return true
	})
	if _, ok := errors.AsType[*fs.PathError](err); ok {
		return 0, err
	}
	if err != nil {
		slog.Warn("msgstore: skipping damaged segment", "file", path, "err", err)
	}
	return uint64(highest), nil
}

// findMaxSeqInDir returns the highest sequence ID in the segment files of dir.
// Returns 0 if the directory is empty or has no messages.
func findMaxSeqInDir(pool *FilePool, dir string, maxMsgSize int64) (uint64, error) {
	segments, err := listSegments(dir)
	if err != nil {
		return 0, err
	}

	var maxSeq uint64
	for _, seg := range segments {
		last := seg.maxSeq
		if seg.isPending() {
			if last, err = highestSeq(pool, seg.path, maxMsgSize); err != nil {
				return 0, err
			}
		}
		maxSeq = max(maxSeq, last)
	}

	return maxSeq, nil
}
