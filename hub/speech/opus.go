package speech

import (
	"bytes"
	"encoding/binary"

	"github.com/thesyncim/gopus"
	"github.com/thesyncim/gopus/container/ogg"
)

const (
	// opusBitrate 是语音转写用的目标码率（24 kbps），比 16 kHz PCM 小约 10 倍，人声清晰度无损。
	opusBitrate = 24000
	// opusFrameSamples 是 20 ms 一帧在 SampleRate 下的采样数（16 kHz 时为 320）。
	opusFrameSamples = SampleRate / 50
	// opusGranuleRate 是 Ogg Opus 颗粒位置固定的 48 kHz 时钟（RFC 7845）。
	opusGranuleRate = 48000
	opusMaxPacket   = 4000
)

// encodeOggOpus 把 16 kHz 单声道 16 位小端 PCM 编码成 Ogg Opus 字节流。
func encodeOggOpus(pcm []byte) ([]byte, error) {
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{
		SampleRate:  SampleRate,
		Channels:    1,
		Application: gopus.ApplicationVoIP,
	})
	if err != nil {
		return nil, err
	}
	if err := enc.SetBitrate(opusBitrate); err != nil {
		return nil, err
	}
	enc.SetVBR(true)
	if err := enc.SetFrameSize(opusFrameSamples); err != nil {
		return nil, err
	}

	lookahead := enc.Lookahead()
	scale48k := opusGranuleRate / SampleRate
	totalSamples := len(pcm) / 2
	paddedSamples := totalSamples + lookahead
	numFrames := (paddedSamples + opusFrameSamples - 1) / opusFrameSamples
	if numFrames == 0 {
		numFrames = 1
	}

	var buf bytes.Buffer
	buf.Grow(max(len(pcm)/8, 1024))
	writer, err := ogg.NewWriterWithConfig(&buf, ogg.WriterConfig{
		SampleRate: SampleRate,
		Channels:   1,
		PreSkip:    uint16(lookahead * scale48k),
	})
	if err != nil {
		return nil, err
	}

	frame := make([]int16, opusFrameSamples)
	packet := make([]byte, opusMaxPacket)
	frameSamples48k := opusFrameSamples * scale48k
	targetGranule := paddedSamples * scale48k

	for i := range numFrames {
		base := i * opusFrameSamples
		for j := range opusFrameSamples {
			idx := base + j
			if idx < totalSamples {
				frame[j] = int16(binary.LittleEndian.Uint16(pcm[idx*2:]))
			} else {
				frame[j] = 0
			}
		}
		n, err := enc.EncodeInt16(frame, packet)
		if err != nil {
			return nil, err
		}
		if i < numFrames-1 {
			if err := writer.WritePacket(packet[:n], frameSamples48k); err != nil {
				return nil, err
			}
		} else {
			finalSamples48k := targetGranule - i*frameSamples48k
			if err := writer.WriteFinalPacket(packet[:n], finalSamples48k); err != nil {
				return nil, err
			}
		}
	}
	return buf.Bytes(), nil
}
