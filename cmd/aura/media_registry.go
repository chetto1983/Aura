package main

import (
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// mediaToolHandles retains the media generation tools so serve boot can inject their
// live dependencies. Every other registry keeps the zero values: the tools stay
// discoverable and refuse at call time.
type mediaToolHandles struct {
	ImageGenerate *tools.ImageGenerate
	VideoGenerate *tools.VideoGenerate
	VoiceGenerate *tools.VoiceGenerate
}

func registerMediaTools(reg *tools.Registry, router *usersandbox.SandboxRouter) mediaToolHandles {
	handles := mediaToolHandles{
		ImageGenerate: &tools.ImageGenerate{},
		VideoGenerate: &tools.VideoGenerate{},
		VoiceGenerate: &tools.VoiceGenerate{Router: router},
	}
	reg.Register(handles.ImageGenerate)
	reg.Register(handles.VideoGenerate)
	reg.Register(handles.VoiceGenerate)
	return handles
}
