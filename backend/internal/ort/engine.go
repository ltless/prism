package ort

import (
	"fmt"
	"log"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ltless/prism/internal/ort/internal/sys"
)

// DefaultEnvName æ˜¯ CreateEnv çš„é»˜è®¤ logidã€‚
const DefaultEnvName = "younland/onnxruntime"

// defaultEngine ç”± NewEngine è®¾ç½®ï¼Œä¾›åŒ…çº§ NewTensor ä½¿ç”¨ã€‚
var (
	defaultEngineMu sync.RWMutex
	defaultEngine   *Engine
)

func getDefaultEngine() *Engine {
	defaultEngineMu.RLock()
	defer defaultEngineMu.RUnlock()
	return defaultEngine
}

func setDefaultEngine(e *Engine) {
	defaultEngineMu.Lock()
	defer defaultEngineMu.Unlock()
	defaultEngine = e
}

// errAPIUnavailable æž„é€ ç´¢å¼•ä¸å¯ç”¨é”™è¯¯ã€‚
func errAPIUnavailable(idx uint32) error {
	return fmt.Errorf("onnxruntime C API function at index %d is not available in this runtime", idx)
}

// Engine æŽ¨ç†å¼•æ“Žä¸Šä¸‹æ–‡ã€‚ä¸€å¥—äºŒè¿›åˆ¶å¯åŠ è½½ 1.23 ~ 1.31 ä»»æ„ç‰ˆæœ¬çš„ onnxruntime åŠ¨æ€åº“ã€‚
type Engine struct {
	handle    uintptr
	version   Version // è¿è¡Œæ—¶çœŸå®žç‰ˆæœ¬ï¼ˆæ¥è‡ª GetVersionStringï¼‰
	apiVer    uint32  // åå•†å‡ºçš„ OrtApi è¡¨ç‰ˆæœ¬ï¼ˆ<= apiMaxVersionï¼‰
	lastIndex uint32  // å½“å‰ OrtApi è¡¨çš„æœ€åŽä¸€ä¸ªæœ‰æ•ˆç´¢å¼•

	apiBase *ortApiBase
	api     *ortApi
	funcs   *apiFuncs

	envHandle EnvHandle
	memInfo   MemoryInfoHandle
}

// engineConfig NewEngine çš„å¯é€‰é…ç½®ã€‚
type engineConfig struct {
	libraryPath string
	strict      bool
	envName     string
}

// Option å¼•æ“Žé…ç½®é€‰é¡¹ã€‚
type Option func(*engineConfig)

// WithLibraryPath æŒ‡å®š onnxruntime åŠ¨æ€åº“è·¯å¾„ï¼Œé»˜è®¤ DefaultLibraryPath()ã€‚
func WithLibraryPath(path string) Option {
	return func(c *engineConfig) { c.libraryPath = path }
}

// WithStrictVersion å¼€å¯ä¸¥æ ¼ç‰ˆæœ¬æ¨¡å¼ï¼šåŠ è½½é«˜äºŽå·²éªŒè¯ä¸Šé™ï¼ˆ1.31ï¼‰çš„ onnxruntime æ—¶
// æ‹’ç»å¯åŠ¨è€Œä¸æ˜¯ä»…è­¦å‘Šã€‚é»˜è®¤å…³é—­ã€‚
func WithStrictVersion(strict bool) Option {
	return func(c *engineConfig) { c.strict = strict }
}

// WithEnvName æŒ‡å®š CreateEnv çš„ logidï¼Œé»˜è®¤ DefaultEnvNameã€‚
func WithEnvName(name string) Option {
	return func(c *engineConfig) { c.envName = name }
}

// NewEngine åŠ è½½ onnxruntime åŠ¨æ€åº“å¹¶å®Œæˆåˆå§‹åŒ–ã€‚
//
// ç‰ˆæœ¬é—¨ç¦ï¼šä½ŽäºŽ 1.23 æ‹’ç»å¯åŠ¨ï¼›1.23 ~ 1.31 ç›´æŽ¥å·¥ä½œï¼›é«˜äºŽ 1.31 é»˜è®¤æ‰“å°è­¦å‘ŠåŽæ”¾è¡Œï¼Œ
// WithStrictVersion(true) æ—¶æ‹’ç»ã€‚å‡½æ•°è¡¨æŒ‰è¿è¡Œæ—¶å®žé™…ç‰ˆæœ¬åå•†ï¼ŒåŒä¸€å¥—ä»£ç å¯è·¨ç‰ˆæœ¬è¿è¡Œã€‚
func NewEngine(options ...Option) (*Engine, error) {
	cfg := engineConfig{
		libraryPath: DefaultLibraryPath(),
		envName:     DefaultEnvName,
	}
	for _, o := range options {
		o(&cfg)
	}

	preloadDependencies(cfg.libraryPath)
	handle, err := sys.LoadLibrary(cfg.libraryPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load onnxruntime library: %w (è¯·ç¡®è®¤ CPU/GPU æž„å»ºä¸Žä¾èµ–çŽ¯å¢ƒåŒ¹é…)", err)
	}
	fail := func(err error) (*Engine, error) {
		sys.FreeLibrary(handle)
		return nil, err
	}

	// OrtGetApiBase æ˜¯æ‰€æœ‰ç‰ˆæœ¬éƒ½æœ‰çš„å¯¼å‡ºå‡½æ•°
	var getAPIBase func() *ortApiBase
	purego.RegisterLibFunc(&getAPIBase, handle, "OrtGetApiBase")
	apiBase := getAPIBase()
	if apiBase == nil {
		return fail(fmt.Errorf("OrtGetApiBase returned nil"))
	}

	e := &Engine{handle: handle, apiBase: apiBase, funcs: &apiFuncs{}}

	purego.RegisterFunc(&e.funcs.getVersionString, apiBase.GetVersionString)
	ver, err := parseVersion(e.funcs.getVersionString())
	if err != nil {
		return fail(fmt.Errorf("failed to parse onnxruntime version: %w", err))
	}
	e.version = ver

	// ç‰ˆæœ¬é—¨ç¦
	warn, err := checkVersionSupport(ver, cfg.strict)
	if err != nil {
		return fail(err)
	}
	if warn != "" {
		log.Printf("[onnxruntime] WARNING: %s", warn)
	}

	// åå•† OrtApi è¡¨ç‰ˆæœ¬å¹¶ç»‘å®šå‡½æ•°
	e.apiVer = resolveAPIVersion(ver)
	e.lastIndex = apiLastIndex[e.apiVer]
	var getAPI func(uint32) *ortApi
	purego.RegisterFunc(&getAPI, apiBase.GetAPI)
	e.api = getAPI(e.apiVer)
	if e.api == nil {
		return fail(fmt.Errorf("failed to get OrtApi for version %d (onnxruntime %s)", e.apiVer, ver))
	}
	e.bindAPIFuncs()

	// æ ¸å¿ƒå‡½æ•°è‡ªæ£€
	if err := e.require(
		idxCreateStatus, idxGetErrorCode, idxGetErrorMessage, idxReleaseStatus,
		idxCreateEnv, idxReleaseEnv,
		idxGetAllocatorWithDefaultOptions, idxAllocatorFree,
		idxCreateCpuMemoryInfo, idxReleaseMemoryInfo,
		idxCreateSessionOptions, idxReleaseSessionOptions,
		idxCreateSession, idxCreateSessionFromArray, idxRun, idxReleaseSession,
		idxSessionGetInputCount, idxSessionGetOutputCount,
		idxSessionGetInputName, idxSessionGetOutputName,
		idxSessionGetInputTypeInfo, idxSessionGetOutputTypeInfo,
		idxCastTypeInfoToTensorInfo, idxReleaseTypeInfo,
		idxCreateTensorWithDataAsOrtValue, idxGetTensorMutableData,
		idxGetTensorTypeAndShape, idxGetTensorElementType,
		idxGetDimensionsCount, idxGetDimensions, idxGetTensorShapeElementCount,
		idxReleaseValue, idxReleaseTensorTypeAndShapeInfo,
	); err != nil {
		return fail(fmt.Errorf("onnxruntime %s lacks required C API functions: %w", ver, err))
	}

	if err := e.initEnv(cfg.envName); err != nil {
		return fail(err)
	}
	if err := e.initMemInfo(); err != nil {
		e.cleanup()
		return fail(err)
	}

	setDefaultEngine(e)
	return e, nil
}

func (e *Engine) initEnv(name string) error {
	namePtr, err := stringToCString(name)
	if err != nil {
		return err
	}
	if err := e.checkStatus(e.funcs.createEnv(LogError, namePtr, &e.envHandle)); err != nil {
		return fmt.Errorf("failed to create env: %w", err)
	}
	return nil
}

func (e *Engine) initMemInfo() error {
	if err := e.checkStatus(e.funcs.createCpuMemoryInfo(DeviceAllocator, DefaultMemType, &e.memInfo)); err != nil {
		return fmt.Errorf("failed to create cpu memory info: %w", err)
	}
	return nil
}

// Version è¿”å›žåŠ è½½çš„è¿è¡Œæ—¶ç‰ˆæœ¬ï¼Œä¾‹å¦‚ "1.23.2"ã€‚
func (e *Engine) Version() Version { return e.version }

// VersionString è¿”å›žåŠ è½½çš„è¿è¡Œæ—¶ç‰ˆæœ¬å­—ç¬¦ä¸²ï¼Œä¾‹å¦‚ "1.23.2"ã€‚
func (e *Engine) VersionString() string { return e.version.String() }

// APIVersion è¿”å›žä¸Žè¿è¡Œæ—¶åå•†å‡ºçš„ OrtApi è¡¨ç‰ˆæœ¬ï¼ˆ23 ~ 27ï¼‰ã€‚
func (e *Engine) APIVersion() uint32 { return e.apiVer }

// cleanup é‡Šæ”¾ env / memory infoï¼Œå¯é‡å¤è°ƒç”¨ã€‚
func (e *Engine) cleanup() {
	if e.memInfo != 0 {
		e.funcs.releaseMemoryInfo(e.memInfo)
		e.memInfo = 0
	}
	if e.envHandle != 0 {
		e.funcs.releaseEnv(e.envHandle)
		e.envHandle = 0
	}
}

// Destroy é‡Šæ”¾èµ„æºã€‚
//
// è°ƒç”¨é¡ºåºï¼šsession ç”± env åˆ›å»ºå¹¶å¼•ç”¨ envï¼Œå¿…é¡»å…ˆé‡Šæ”¾æ‰€æœ‰ Sessionï¼ˆåŠç”±å®ƒä»¬äº§å‡ºçš„
// Valueï¼‰ï¼Œå†è°ƒç”¨æœ¬æ–¹æ³•ã€‚Destroy ä¹‹åŽåŒ…çº§ NewTensor ä¼šè¿”å›ž "engine not initialized"ã€‚
//
// æ³¨æ„ï¼šä¸Žå®˜æ–¹ C# / Python ç»‘å®šä¸€è‡´ï¼Œè¿™é‡Œä¸å¸è½½åŠ¨æ€åº“æœ¬èº«ï¼Œé¿å… ORT é™æ€æžæž„å´©æºƒã€‚
func (e *Engine) Destroy() {
	e.cleanup()

	defaultEngineMu.Lock()
	if defaultEngine == e {
		defaultEngine = nil
	}
	defaultEngineMu.Unlock()

	if e.handle != 0 {
		sys.FreeLibrary(e.handle)
		e.handle = 0
	}
}

// checkStatus æ£€æŸ¥ OrtStatus å¹¶è½¬ä¸º Go errorã€‚
func (e *Engine) checkStatus(status StatusHandle) error {
	if status == 0 {
		return nil
	}
	defer e.funcs.releaseStatus(status)

	code := e.funcs.getErrorCode(status)
	msgPtr := e.funcs.getErrorMessage(status)
	msg := cStringToString((*byte)(msgPtr))

	return fmt.Errorf("onnxruntime error [code %d]: %s", code, msg)
}

