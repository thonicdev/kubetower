package runtimeinspect

// toolsRepository is where the kubetower-tools image is published, built from
// tools/Dockerfile.
const toolsRepository = "ghcr.io/thonicdev/kubetower-tools"

// defaultToolsImage is the kubetower-tools image this build pins, always by
// digest: the index of both platforms, signed by tools-image.yml on main and
// attested. SettingToolsImage and KT_TOOLS_IMAGE override it.
const defaultToolsImage = toolsRepository + "@sha256:34e2c1d9802c6c755d6b58d19b3fbf928110ce00796138b8d2ec5f9142531d09"
