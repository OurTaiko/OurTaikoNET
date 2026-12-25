package audio

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

// ffmpeg can conceal broken frame boundaries or a truncated last frame. Check
// framing first, then let the decoder validate compressed audio. This supports
// MPEG-1/2/2.5 Layer III CBR/VBR and common ID3v2, ID3v1 and APE metadata.
func checkMP3(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if b, err = mp3Frames(b); err != nil {
		return err
	}
	frames, stream := 0, byte(0)
	for len(b) > 0 {
		if len(b) < 4 || b[0] != 255 || b[1]&224 != 224 {
			return fmt.Errorf("invalid MP3 frame boundary")
		}
		version, layer := (b[1]>>3)&3, (b[1]>>1)&3
		bitrate, frequency := b[2]>>4, (b[2]>>2)&3
		if version == 1 || layer != 1 || bitrate == 0 || bitrate == 15 || frequency == 3 {
			return fmt.Errorf("unsupported MP3 frame header")
		}
		// Bitrate may vary, but the MPEG version and sampling rate may not.
		identity := version<<2 | frequency
		if frames > 0 && identity != stream {
			return fmt.Errorf("inconsistent MP3 stream")
		}
		stream = identity
		rates := [...]int{44100, 48000, 32000}
		rate := rates[frequency]
		bitrates := [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
		factor := 144000
		if version != 3 {
			rate /= 2
			factor = 72000
			bitrates = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
			if version == 0 {
				rate /= 2
			}
		}
		size := factor*bitrates[bitrate]/rate + int((b[2]>>1)&1)
		if size > len(b) {
			return fmt.Errorf("truncated MP3 frame")
		}
		b = b[size:]
		frames++
	}
	if frames < 2 {
		return fmt.Errorf("missing MP3 audio frames")
	}
	return nil
}

// mp3Frames is an MP3 file without the tags around its frames: ID3v2 before them, ID3v1 and APE
// after them.
func mp3Frames(b []byte) ([]byte, error) {
	if len(b) >= 128 && string(b[len(b)-128:len(b)-125]) == "TAG" {
		b = b[:len(b)-128]
	}
	if len(b) >= 32 && string(b[len(b)-32:len(b)-24]) == "APETAGEX" {
		footer := b[len(b)-32:]
		size := int64(binary.LittleEndian.Uint32(footer[12:16]))
		if size < 32 || size > int64(len(b)) {
			return nil, fmt.Errorf("invalid APE tag length")
		}
		b = b[:int64(len(b))-size]
		if len(b) >= 32 && string(b[len(b)-32:len(b)-24]) == "APETAGEX" {
			b = b[:len(b)-32]
		}
	}
	for bytes.HasPrefix(b, []byte("ID3")) {
		if len(b) < 10 || b[3] < 2 || b[3] > 4 || b[4] == 255 {
			return nil, fmt.Errorf("invalid ID3 header")
		}
		size := 0
		for _, n := range b[6:10] {
			if n&128 != 0 {
				return nil, fmt.Errorf("invalid ID3 size")
			}
			size = size<<7 | int(n)
		}
		size += 10
		if b[3] == 4 && b[5]&16 != 0 {
			size += 10 // ID3v2.4 footer is not included in the tag size.
		}
		if size > len(b) {
			return nil, fmt.Errorf("truncated ID3 tag")
		}
		b = b[size:]
	}
	return b, nil
}

// decoderDelay is how many samples late a Layer III decoder's output is by its own working.
const decoderDelay = 529

// mp3Lead is how many samples into what FFmpeg decodes of an MP3, dropping nothing, the game's
// playback of it starts; negative when the game plays silence before it. BASS, which the game
// decodes with, drops the decoder's delay from every MP3, and the encoder's too when the file
// says it. FFmpeg by itself does so only for encoders it knows by name, and is 529 samples
// (12 ms) late against the game for the other files. What BASS does was read off version 2.4.18,
// sample by sample:
//
//   - a Xing (or Info) header with the LAME extension, which LAME, FFmpeg and others write: the
//     delay it says and the decoder's, whatever encoder it names; one that names none says
//     nothing;
//   - a VBRI header, which Fraunhofer's encoders write: the delay it says, the decoder's
//     included, but at least the decoder's; and the frame that holds the header is played, as
//     silence, where FFmpeg passes over it.
func mp3Lead(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if b, err = mp3Frames(b); err != nil {
		return 0, err
	}
	if len(b) < 4 {
		return 0, fmt.Errorf("missing MP3 audio frames")
	}
	mpeg1, mono := (b[1]>>3)&3 == 3, b[3]>>6 == 3
	if at := 4 + 32; len(b) >= at+8 && string(b[at:at+4]) == "VBRI" {
		frame := 576
		if mpeg1 {
			frame = 1152
		}
		return max(decoderDelay, int(binary.BigEndian.Uint16(b[at+6:]))) - frame, nil
	}
	// A Xing header stands after the side information, whose size goes by the MPEG version and
	// whether the frame is mono.
	at := 4 + 17
	switch {
	case mpeg1 && !mono:
		at = 4 + 32
	case !mpeg1 && mono:
		at = 4 + 9
	}
	if len(b) < at+8 || (string(b[at:at+4]) != "Xing" && string(b[at:at+4]) != "Info") {
		return decoderDelay, nil
	}
	// Its optional fields: frame count, byte count, seek table, quality.
	flags := binary.BigEndian.Uint32(b[at+4:])
	at += 8
	for bit, size := range []int{4, 4, 100, 4} {
		if flags&(1<<bit) != 0 {
			at += size
		}
	}
	// The extension: the encoder's name (9 bytes), 12 bytes of other things, then the delay and
	// the padding, 12 bits each.
	if len(b) < at+24 || b[at] == 0 {
		return decoderDelay, nil
	}
	return decoderDelay + int(b[at+21])<<4 + int(b[at+22])>>4, nil
}
