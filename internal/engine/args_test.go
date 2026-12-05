package engine

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestBuildCommandPlanAllModes(t *testing.T) {
	probe := &MediaProbe{Path: "/tmp/in.mp4", DurationSec: 60}

	// 1. Convert mode (Target size MB)
	plan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			Container:    "mp4",
			VideoCodec:   "libx264",
			QualityMode:  "target_mb",
			TargetSizeMB: 24,
			ScaleHeight:  720,
		},
	}, probe)
	if err != nil {
		t.Fatalf("convert plan: %v", err)
	}
	if len(plan.Steps) != 1 || !slices.Contains(plan.Steps[0].Args, "-b:v") {
		t.Fatalf("expected -b:v in target_mb mode, got %v", plan.Steps[0].Args)
	}

	// 2. Incompatible codec/container rejected
	_, err = BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			Container:  "webm",
			VideoCodec: "libx264",
		},
	}, probe)
	if !errors.Is(err, ErrUnsupportedCodecContainer) {
		t.Fatalf("expected ErrUnsupportedCodecContainer, got %v", err)
	}

	// 3. Trim mode (multi-clip)
	trimPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeTrim,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Clips: []ClipSegment{
			{ID: "c1", StartSec: 5, EndSec: 15},
			{ID: "c2", StartSec: 20, EndSec: 30},
		},
		Opts: TranscodeOptions{LosslessCut: true, Container: "mp4"},
	}, probe)
	if err != nil {
		t.Fatalf("trim plan: %v", err)
	}
	if len(trimPlan.Steps) != 2 || !slices.Contains(trimPlan.Steps[0].Args, "copy") {
		t.Fatalf("expected 2 lossless copy steps, got %+v", trimPlan.Steps)
	}

	// 4. Streams mode (loudnorm + strip metadata)
	stPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeStreams,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			Container:     "mp4",
			AudioTrackIdx: 0,
			Loudnorm:      true,
			StripMetadata: true,
			SubMode:       "strip",
		},
	}, probe)
	if err != nil {
		t.Fatalf("streams plan: %v", err)
	}
	if !slices.Contains(stPlan.Steps[0].Args, "-sn") || !slices.Contains(stPlan.Steps[0].Args, "-map_metadata") {
		t.Fatalf("expected -sn and -map_metadata in streams args: %v", stPlan.Steps[0].Args)
	}

	// 5. Frames mode (2-pass GIF & contact sheet)
	gifPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeFrames,
		InputPaths: []string{"/tmp/in.mp4"},
		StartSec:   2,
		EndSec:     8,
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			FramesOp: "gif",
			GIFFPS:   15,
			GIFWidth: 480,
		},
	}, probe)
	if err != nil {
		t.Fatalf("gif plan: %v", err)
	}
	if len(gifPlan.Steps) != 1 || gifPlan.Steps[0].DurationSec != 6 {
		t.Fatalf("unexpected gif plan: %+v", gifPlan)
	}
}

func TestBuildCommandPlanHardwareAccelAndFallback(t *testing.T) {
	probe := &MediaProbe{Path: "/tmp/in.mp4", DurationSec: 60}

	// 1. VideoToolbox GPU decode + encode + pure CPU FallbackArgs
	vtPlan := HWPlan{
		Mode:          HWAccelAuto,
		Backend:       HWBackendVideoToolbox,
		DecodeMethod:  "videotoolbox",
		H264Encoder:   "h264_videotoolbox",
		HEVCEncoder:   "hevc_videotoolbox",
		ProResEncoder: "prores_videotoolbox",
	}
	plan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			Container:  "mp4",
			VideoCodec: "libx264",
			CRF:        23,
		},
		HW: vtPlan,
	}, probe)
	if err != nil {
		t.Fatalf("vt convert plan: %v", err)
	}
	args := plan.Steps[0].Args
	fb := plan.Steps[0].FallbackArgs
	if !slices.Contains(args, "-hwaccel") || !slices.Contains(args, "videotoolbox") || !slices.Contains(args, "h264_videotoolbox") || !slices.Contains(args, "-allow_sw") {
		t.Fatalf("expected videotoolbox hwaccel & encoder in args: %v", args)
	}
	if len(fb) == 0 || slices.Contains(fb, "-hwaccel") || !slices.Contains(fb, "libx264") {
		t.Fatalf("expected pure CPU libx264 FallbackArgs, got %v", fb)
	}

	// 2. NVENC, QSV, AMF, VA-API encoder mappings
	for _, tc := range []struct {
		name    string
		hw      HWPlan
		wantEnc string
		wantArg string
	}{
		{
			name:    "nvenc",
			hw:      HWPlan{Mode: HWAccelAuto, Backend: HWBackendCUDA, DecodeMethod: "cuda", H264Encoder: "h264_nvenc"},
			wantEnc: "h264_nvenc",
			wantArg: "-cq",
		},
		{
			name:    "qsv",
			hw:      HWPlan{Mode: HWAccelAuto, Backend: HWBackendQSV, DecodeMethod: "qsv", H264Encoder: "h264_qsv"},
			wantEnc: "h264_qsv",
			wantArg: "-global_quality",
		},
		{
			name:    "amf",
			hw:      HWPlan{Mode: HWAccelAuto, Backend: HWBackendAMF, DecodeMethod: "d3d11va", H264Encoder: "h264_amf"},
			wantEnc: "h264_amf",
			wantArg: "-qp_i",
		},
		{
			name:    "vaapi",
			hw:      HWPlan{Mode: HWAccelAuto, Backend: HWBackendVAAPI, DecodeMethod: "vaapi", DecodeDevice: "/dev/dri/renderD128", H264Encoder: "h264_vaapi"},
			wantEnc: "h264_vaapi",
			wantArg: "hwupload",
		},
	} {
		p, err := BuildCommandPlan(JobSpec{
			Mode:       ModeConvert,
			InputPaths: []string{"/tmp/in.mp4"},
			OutputDir:  "/tmp/out",
			Opts:       TranscodeOptions{Container: "mp4", VideoCodec: "libx264", CRF: 22},
			HW:         tc.hw,
		}, probe)
		if err != nil {
			t.Fatalf("%s plan: %v", tc.name, err)
		}
		if !slices.Contains(p.Steps[0].Args, tc.wantEnc) {
			t.Fatalf("%s: expected encoder %s in %v", tc.name, tc.wantEnc, p.Steps[0].Args)
		}
		foundArg := false
		for _, a := range p.Steps[0].Args {
			if a == tc.wantArg || (tc.wantArg == "hwupload" && slices.Contains([]string{a}, a) && len(a) >= len("hwupload") && (a == "format=nv12,hwupload")) {
				foundArg = true
			}
		}
		if !foundArg {
			t.Fatalf("%s: expected %q in %v", tc.name, tc.wantArg, p.Steps[0].Args)
		}
	}

	// 3. DecodeOnly uses -hwaccel but keeps CPU libx264 encoder
	decOnly := HWPlan{Mode: HWAccelDecodeOnly, Backend: HWBackendVideoToolbox, DecodeMethod: "videotoolbox"}
	decPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{Container: "mp4", VideoCodec: "libx264", CRF: 23},
		HW:         decOnly,
	}, probe)
	if err != nil {
		t.Fatalf("decode_only plan: %v", err)
	}
	if !slices.Contains(decPlan.Steps[0].Args, "-hwaccel") || !slices.Contains(decPlan.Steps[0].Args, "libx264") {
		t.Fatalf("expected -hwaccel + libx264 in decode_only, got %v", decPlan.Steps[0].Args)
	}

	// 4. Lossless trim copy skips -hwaccel and has no FallbackArgs
	losslessPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeTrim,
		InputPaths: []string{"/tmp/in.mp4"},
		StartSec:   1,
		EndSec:     10,
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{LosslessCut: true, Container: "mp4"},
		HW:         vtPlan,
	}, probe)
	if err != nil {
		t.Fatalf("lossless trim plan: %v", err)
	}
	if slices.Contains(losslessPlan.Steps[0].Args, "-hwaccel") || len(losslessPlan.Steps[0].FallbackArgs) != 0 {
		t.Fatalf("expected lossless trim copy to skip -hwaccel and FallbackArgs, got args=%v fb=%v", losslessPlan.Steps[0].Args, losslessPlan.Steps[0].FallbackArgs)
	}
}

func TestCRFPreservationSubtitlesAudioAndEvenScale(t *testing.T) {
	probe := &MediaProbe{
		Path:         "/tmp/in.mp4",
		DurationSec:  30,
		VideoStreams: []VideoStreamInfo{{Index: 0, Codec: "h264", Width: 1920, Height: 1080}},
		AudioStreams: []AudioStreamInfo{{Index: 1, Codec: "aac", Channels: 2}},
	}

	// 1. CRF 16 preserved in Trim re-encode and Subtitle burn (no upward clamping to 20/21).
	trimPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeTrim,
		InputPaths: []string{"/tmp/in.mp4"},
		StartSec:   1,
		EndSec:     10,
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{LosslessCut: false, Container: "mp4", VideoCodec: "libx264", CRF: 16},
	}, probe)
	if err != nil {
		t.Fatalf("trim crf 16: %v", err)
	}
	if !slices.Contains(trimPlan.Steps[0].Args, "16") {
		t.Fatalf("expected CRF 16 preserved in trim re-encode, got %v", trimPlan.Steps[0].Args)
	}

	// 2. Subtitle burn escapes [, ], ,, ; and routes through HW encoder + CPU fallback.
	subPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeStreams,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts: TranscodeOptions{
			Container:       "mp4",
			VideoCodec:      "libx264",
			CRF:             15,
			SubMode:         "burn",
			ExternalSubPath: "/tmp/[Sub] Movie, 2025;1.srt",
		},
		HW: HWPlan{Mode: HWAccelAuto, Backend: HWBackendVideoToolbox, DecodeMethod: "videotoolbox", H264Encoder: "h264_videotoolbox"},
	}, probe)
	if err != nil {
		t.Fatalf("sub burn: %v", err)
	}
	joined := strings.Join(subPlan.Steps[0].Args, " ")
	if !strings.Contains(joined, `\[Sub\]`) || !strings.Contains(joined, `\,`) || !strings.Contains(joined, `\;`) {
		t.Fatalf("expected escaped [, ], ,, ; in subtitles filter, got %s", joined)
	}
	if !slices.Contains(subPlan.Steps[0].Args, "h264_videotoolbox") || !slices.Contains(subPlan.Steps[0].FallbackArgs, "libx264") || !slices.Contains(subPlan.Steps[0].FallbackArgs, "15") {
		t.Fatalf("expected HW burn + CPU CRF 15 fallback, got args=%v fb=%v", subPlan.Steps[0].Args, subPlan.Steps[0].FallbackArgs)
	}

	// 3. WebM soft-mux uses webvtt; Convert copy honors MuteAudio; Frames rejects audio-only.
	webmSub, err := BuildCommandPlan(JobSpec{
		Mode:       ModeStreams,
		InputPaths: []string{"/tmp/in.webm"},
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{Container: "webm", SubMode: "soft_mux", ExternalSubPath: "/tmp/sub.vtt"},
	}, probe)
	if err != nil || !slices.Contains(webmSub.Steps[0].Args, "webvtt") {
		t.Fatalf("expected webvtt for webm soft-mux, got err=%v args=%v", err, webmSub.Steps)
	}

	convCopyMute, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{Container: "mp4", VideoCodec: "copy", MuteAudio: true},
	}, probe)
	if err != nil || !slices.Contains(convCopyMute.Steps[0].Args, "-an") || !slices.Contains(convCopyMute.Steps[0].Args, "+faststart") {
		t.Fatalf("expected -an and +faststart for convert copy+mute, got err=%v args=%v", err, convCopyMute.Steps)
	}

	audioOnlyProbe := &MediaProbe{Path: "/tmp/song.mp3", DurationSec: 60, AudioStreams: []AudioStreamInfo{{Index: 0, Codec: "mp3"}}}
	if _, err := BuildCommandPlan(JobSpec{
		Mode:       ModeFrames,
		InputPaths: []string{"/tmp/song.mp3"},
		OutputDir:  "/tmp/out",
	}, audioOnlyProbe); !errors.Is(err, ErrNoVideoStream) {
		t.Fatalf("expected ErrNoVideoStream for audio-only frames mode, got %v", err)
	}

	// 4. Even-height scale filter, hvc1 in MOV, CPU prores_ks without -crf.
	hevcMov, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{Container: "mov", VideoCodec: "libx265", ScaleHeight: 720},
	}, probe)
	if err != nil {
		t.Fatalf("hevc mov: %v", err)
	}
	movJoined := strings.Join(hevcMov.Steps[0].Args, " ")
	if !strings.Contains(movJoined, "trunc(min(ih\\,720)/2)*2") || !strings.Contains(movJoined, "-tag:v hvc1") {
		t.Fatalf("expected even scale and -tag:v hvc1 for libx265 in mov, got %s", movJoined)
	}

	proresPlan, err := BuildCommandPlan(JobSpec{
		Mode:       ModeConvert,
		InputPaths: []string{"/tmp/in.mp4"},
		OutputDir:  "/tmp/out",
		Opts:       TranscodeOptions{Container: "mov", VideoCodec: "prores_ks"},
	}, probe)
	if err != nil || slices.Contains(proresPlan.Steps[0].Args, "-crf") || !slices.Contains(proresPlan.Steps[0].Args, "yuv422p10le") {
		t.Fatalf("expected CPU prores_ks without -crf and with yuv422p10le, got err=%v args=%v", err, proresPlan.Steps)
	}
}
