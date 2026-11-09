# AI and GPU integration (plan; nothing implemented)

Separate capabilities, never conflated: (1) call a model over HTTP, (2) local CPU inference, (3) GPU inference, (4) training,
(5) custom tensor ops, (6) Python interop, (7) production serving.
Order: C-ABI FFI with pinning/handles -> tensor type (shape, strides, dtype, device, views) -> DLPack import/export ->
ONNX Runtime C API CPU inference -> CUDA driver API (detect, alloc, copy, streams) -> TensorFlow C API subset -> serving.
Rules: never expose raw pointers to GC objects (non-moving today, but pin anyway); GPU buffers freed only after their stream
completes; GPU memory accounted separately from the GC heap; no silent GPU->CPU fallback; "zero-copy" claimed per verified
combination (layout, device, sync, lifetime). **Open and unverified:** current TensorFlow C API scope, ONNX Runtime/CUDA
version matrix, DLPack version ABI. Research these from official docs before designing; GPU tests need hardware (none checked here).
