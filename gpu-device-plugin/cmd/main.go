package main

import (
	"flag"
	"os"
	"time"

	"k8s.io/klog/v2"
	"k8s.io/kubernetes/pkg/kubelet/deviceplugin"

	"gpu-device-plugin/plugin"
)

func main() {
	klog.InitFlags(nil)
	flag.Parse()

	// Create new GPU device plugin
	gpuPlugin := plugin.NewGPUDevicePlugin()

	// Start device plugin
	for {
		if err := gpuPlugin.Serve(); err != nil {
			klog.Errorf("GPU device plugin failed to start: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		break
	}

	// Wait for shutdown
	select {}
}