package runtimeinspect

// toolsRepository is where the kubetower-tools image is published, built from
// tools/Dockerfile.
const toolsRepository = "ghcr.io/thonicdev/kubetower-tools"

// defaultToolsImage is the kubetower-tools image this build pins, always by
// digest (toolsRepository@sha256:…): empty until that image is published, so
// a cluster then needs SettingToolsImage or KT_TOOLS_IMAGE.
const defaultToolsImage = ""
