package runtimeinspect

// toolsRepository is where the kubetower-tools image is published, built from
// tools/Dockerfile.
const toolsRepository = "ghcr.io/thonicdev/kubetower-tools"

// defaultToolsImage is the kubetower-tools image this build pins, always by
// digest: the index of both platforms, signed by tools-image.yml on main and
// attested. SettingToolsImage and KT_TOOLS_IMAGE override it.
const defaultToolsImage = toolsRepository + "@sha256:98614c5244396b036fecfabbb5be27c680a66a11687f3b4494f781cad5458d2c"
