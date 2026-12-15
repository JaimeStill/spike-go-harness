// Package config declares the service's layered configuration.
//
//   - [Config] is the root: the library capability blocks (log, server),
//     the service-owned read policy, data directory, and store backend, and
//     the shutdown timeout. The timeout comes from go-core's
//     lifecycle.Config, embedded by value and untagged, so shutdown_timeout
//     is a top-level key, and Config.Config is the block the composition
//     root hands the lifecycle Coordinator. Its Merge and Finalize delegate
//     to each block's own, and its Finalize defaults the server's host to
//     127.0.0.1 and refuses one that isn't a loopback address.
//   - [ReadsConfig] is the service-owned read policy, with its own Merge and
//     Finalize; its Limits method hands the policy to a handler as
//     web.Limits. [ReadsEnv] records the environment-variable names its
//     Finalize read.
//   - [DataConfig] is the lab's data directory, with its own Merge and
//     Finalize. [DataEnv] records the environment-variable name its Finalize
//     read.
//   - [StoreConfig] chooses the backend the streams are stored in,
//     [BackendJSONL] by default or [BackendPostgres] with a DSN, with its
//     own Merge and Finalize; its Database method returns the go-database
//     configuration the DSN describes. [StoreEnv] records the
//     environment-variable names its Finalize read, LAB_STORE_BACKEND and
//     LAB_STORE_DSN.
//   - [ModelsConfig] is where the model aliases and the capability models
//     are served, [ModelConfig] one alias's endpoint, whether its model takes
//     images and audio clips, and its window in tokens, [CapabilityConfig]
//     one capability model's endpoint, and [ModelsEnv] the
//     environment-variable names its Finalize read: AI_AGENT_BASE_URL,
//     AI_AGENT_IMAGES, AI_AGENT_AUDIO, AI_AGENT_WINDOW,
//     AI_FRONTIER_BASE_URL, AI_FRONTIER_IMAGES, AI_FRONTIER_AUDIO,
//     AI_FRONTIER_WINDOW, AI_VISION_BASE_URL, AI_AUDIO_BASE_URL, and
//     [TokenVariable]. Its Aliases method returns each configured [Alias],
//     agent first; [AliasAgent] and [AliasFrontier] name them, and
//     [CapabilityVision] and [CapabilityAudio] the capability models.
//   - [SkillsConfig] is where the lab keeps the copies of skills, and each
//     [SkillSource], a directory of skills it gives its sessions beyond its
//     own, with its own Merge and Finalize. [SkillsEnv] records the
//     environment-variable name its Finalize read, LAB_SKILLS_CACHE.
//   - [Load] reads the layered files, decoding each strictly, and finalizes
//     the result under the service's env prefix.
//
// The unexported envPrefix const is the single place a seeded service
// renames its environment namespace.
package config
