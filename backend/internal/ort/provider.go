package ort

import (
	"fmt"
	"unsafe"
)

// Execution provider names reported by ORT.
const (
	ProviderCPU      = "CPUExecutionProvider"
	ProviderCUDA     = "CUDAExecutionProvider"
	ProviderTensorRT = "TensorRTExecutionProvider"
	ProviderDirectML = "DmlExecutionProvider"
)

// EpDevice describes a device exposed by a registered execution provider.
type EpDevice struct {
	handle unsafe.Pointer
	Name   string
	Vendor string
}

// providerOptions is the V2 provider-options flow (create -> update -> append -> release).
type providerOptions[H any] struct {
	create  func(*H) StatusHandle
	update  func(H, **byte, **byte, uintptr) StatusHandle
	release func(H)
	append  func(SessionOptionsHandle, H) StatusHandle
}

func (f *apiFuncs) cudaOptions() providerOptions[CUDAProviderOptionsV2Handle] {
	return providerOptions[CUDAProviderOptionsV2Handle]{
		create:  f.createCUDAProviderOptions,
		update:  f.updateCUDAProviderOptions,
		release: f.releaseCUDAProviderOptions,
		append:  f.appendExecutionProvider_CUDA_V2,
	}
}

func (f *apiFuncs) tensorRTOptions() providerOptions[TensorRTProviderOptionsV2Handle] {
	return providerOptions[TensorRTProviderOptionsV2Handle]{
		create:  f.createTensorRTProviderOptions,
		update:  f.updateTensorRTProviderOptions,
		release: f.releaseTensorRTProviderOptions,
		append:  f.appendExecutionProvider_TensorRT_V2,
	}
}

func (o *SessionOptions) EnableCUDA(options map[string]string) error {
	p := o.engine.funcs.cudaOptions()
	if p.create == nil || p.update == nil || p.release == nil || p.append == nil {
		return fmt.Errorf("CUDA Execution Provider is not supported by onnxruntime %s", o.engine.version)
	}
	return enableProvider(o, p, options)
}

func (o *SessionOptions) EnableTensorRT(options map[string]string) error {
	p := o.engine.funcs.tensorRTOptions()
	if p.create == nil || p.update == nil || p.release == nil || p.append == nil {
		return fmt.Errorf("TensorRT Execution Provider is not supported by onnxruntime %s", o.engine.version)
	}
	return enableProvider(o, p, options)
}

func enableProvider[H any](o *SessionOptions, p providerOptions[H], options map[string]string) error {
	var cfg H
	if err := o.engine.checkStatus(p.create(&cfg)); err != nil {
		return fmt.Errorf("failed to create provider options: %w", err)
	}
	defer p.release(cfg)

	if len(options) > 0 {
		keys := make([]*byte, 0, len(options))
		values := make([]*byte, 0, len(options))
		for k, v := range options {
			key, _ := stringToCString(k)
			value, _ := stringToCString(v)
			keys, values = append(keys, key), append(values, value)
		}
		if err := o.engine.checkStatus(p.update(cfg, slicePtr(keys), slicePtr(values), uintptr(len(keys)))); err != nil {
			return fmt.Errorf("failed to update provider options: %w", err)
		}
	}

	return o.engine.checkStatus(p.append(o.handle, cfg))
}

// GetAvailableProviders returns execution provider names compiled into the library.
func (e *Engine) GetAvailableProviders() []string {
	if e.funcs.getAvailableProviders == nil || e.funcs.releaseAvailableProviders == nil {
		return nil
	}
	var providers **byte
	var count int32
	if err := e.checkStatus(e.funcs.getAvailableProviders(&providers, &count)); err != nil {
		return nil
	}
	defer e.funcs.releaseAvailableProviders(providers, count)

	names := make([]string, 0, count)
	if providers == nil {
		return names
	}
	for _, p := range unsafe.Slice(providers, count) {
		names = append(names, cStringToString(p))
	}
	return names
}

func (e *Engine) IsProviderAvailable(name string) bool {
	for _, p := range e.GetAvailableProviders() {
		if p == name {
			return true
		}
	}
	return false
}

// EpDevices lists devices exposed through the ORT 1.22+ execution provider device API.
func (e *Engine) EpDevices() ([]EpDevice, error) {
	f := e.funcs
	if f.getEpDevices == nil || f.epDeviceEpName == nil {
		return nil, fmt.Errorf("execution provider device API is unavailable in onnxruntime %s", e.version)
	}
	var raw unsafe.Pointer
	var count uintptr
	if err := e.checkStatus(f.getEpDevices(e.envHandle, &raw, &count)); err != nil {
		return nil, fmt.Errorf("get EP devices: %w", err)
	}
	if raw == nil || count == 0 {
		return nil, nil
	}
	ptrs := unsafe.Slice((*unsafe.Pointer)(raw), count)
	devices := make([]EpDevice, 0, count)
	for _, p := range ptrs {
		if p == nil {
			continue
		}
		name := cStringToString(f.epDeviceEpName(p))
		vendor := ""
		if f.epDeviceEpVendor != nil {
			vendor = cStringToString(f.epDeviceEpVendor(p))
		}
		devices = append(devices, EpDevice{handle: p, Name: name, Vendor: vendor})
	}
	return devices, nil
}

// EnableExecutionProvider appends every device belonging to the named execution provider
// (for example ProviderDirectML, "CUDAExecutionProvider", ...) to the session options.
func (o *SessionOptions) EnableExecutionProvider(name string, options map[string]string) error {
	f := o.engine.funcs
	if f.appendExecutionProvider_V2 == nil {
		return fmt.Errorf("SessionOptionsAppendExecutionProvider_V2 is unavailable in onnxruntime %s", o.engine.version)
	}
	devices, err := o.engine.EpDevices()
	if err != nil {
		return err
	}
	var selected []unsafe.Pointer
	for _, d := range devices {
		if d.Name == name {
			selected = append(selected, d.handle)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("execution provider %q is not available", name)
	}

	var keys, values []*byte
	for k, v := range options {
		key, _ := stringToCString(k)
		value, _ := stringToCString(v)
		keys, values = append(keys, key), append(values, value)
	}
	var keysPtr, valuesPtr **byte
	if len(keys) > 0 {
		keysPtr = &keys[0]
		valuesPtr = &values[0]
	}
	status := f.appendExecutionProvider_V2(
		o.handle,
		o.engine.envHandle,
		&selected[0],
		uintptr(len(selected)),
		keysPtr,
		valuesPtr,
		uintptr(len(keys)),
	)
	if err := o.engine.checkStatus(status); err != nil {
		return fmt.Errorf("append execution provider %q: %w", name, err)
	}
	return nil
}
