package plugin

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/net/context"
	"google.golang.org/grpc"

	"k8s.io/klog/v2"
	pluginapi "k8s.io/kubelet/pkg/apis/deviceplugin/v1beta1"
)

const (
	GPUPluginSocket = "/var/lib/kubelet/plugins/gpu-device-plugin/gpu.sock"
	ResourceName    = "nvidia.com/gpu"
)

type GPUDevicePlugin struct {
	devices map[string]*pluginapi.Device
	socket  string
	server  *grpc.Server
}

func NewGPUDevicePlugin() *GPUDevicePlugin {
	return &GPUDevicePlugin{
		devices: getGPUs(),
		socket:  GPUPluginSocket,
	}
}

func getGPUs() map[string]*pluginapi.Device {
	gpus := make(map[string]*pluginapi.Device)

	// In a real implementation, this would detect actual GPUs
	// For this example, we'll simulate 2 GPUs
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("gpu%d", i)
		gpus[id] = &pluginapi.Device{
			ID:     id,
			Health: pluginapi.Healthy,
		}
	}

	return gpus
}

func (gpudp *GPUDevicePlugin) Serve() error {
	// Remove existing socket if present
	if err := os.Remove(gpudp.socket); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove existing socket: %v", err)
	}

	sockDir := filepath.Dir(gpudp.socket)
	if err := os.MkdirAll(sockDir, 0755); err != nil {
		return fmt.Errorf("failed to create socket directory: %v", err)
	}

	sock, err := net.Listen("unix", gpudp.socket)
	if err != nil {
		return fmt.Errorf("failed to listen on socket: %v", err)
	}

	gpudp.server = grpc.NewServer([]grpc.ServerOption{}...)
	pluginapi.RegisterDevicePluginServer(gpudp.server, gpudp)

	go func() {
		klog.V(1).Infof("Starting GPU device plugin server at: %s", gpudp.socket)
		if err := gpudp.server.Serve(sock); err != nil {
			klog.Errorf("GPU device plugin server stopped serving: %v", err)
		}
	}()

	// Wait for the server to start
	time.Sleep(time.Second)

	// Register with Kubelet
	conn, err := grpc.Dial(
		gpudp.socket,
		grpc.WithInsecure(),
		grpc.WithBlock(),
		grpc.WithTimeout(5*time.Second),
	)
	if err != nil {
		return fmt.Errorf("failed to connect to GPU device plugin server: %v", err)
	}
	defer conn.Close()

	client := pluginapi.NewRegistrationClient(conn)
	req := &pluginapi.RegisterRequest{
		Version:      pluginapi.Version,
		Endpoint:     filepath.Base(gpudp.socket),
		ResourceName: ResourceName,
	}

	resp, err := client.Register(context.Background(), req)
	if err != nil {
		return fmt.Errorf("failed to register with Kubelet: %v", err)
	}

	klog.V(1).Infof("GPU device plugin registered successfully: %v", resp)
	return nil
}

func (gpudp *GPUDevicePlugin) GetDevicePluginOptions(ctx context.Context, r *pluginapi.Empty) (*pluginapi.DevicePluginOptions, error) {
	return &pluginapi.DevicePluginOptions{}, nil
}

func (gpudp *GPUDevicePlugin) ListAndWatch(r *pluginapi.Empty, stream pluginapi.DevicePlugin_ListAndWatchServer) error {
	klog.V(1).Infof("GPU device plugin: ListAndWatch called")

	// Send initial list of devices
	resp := &pluginapi.ListAndWatchResponse{
		Devices: make([]*pluginapi.Device, 0, len(gpudp.devices)),
	}
	for _, dev := range gpudp.devices {
		resp.Devices = append(resp.Devices, &pluginapi.Device{
			ID:     dev.ID,
			Health: dev.Health,
		})
	}

	if err := stream.Send(resp); err != nil {
		klog.Errorf("Failed to send device list: %v", err)
		return err
	}

	// In a real implementation, we would watch for changes
	// For this example, we'll just keep the connection alive
	for {
		select {
		case <-stream.Context().Done():
			klog.V(1).Infof("GPU device plugin: ListAndWatch stream closed")
			return nil
		default:
			// Check device health periodically
			healthy := true // In a real implementation, check actual GPU health
			if healthy {
				newResp := &pluginapi.ListAndWatchResponse{
					Devices: make([]*pluginapi.Device, 0, len(gpudp.devices)),
				}
				for _, dev := range gpudp.devices {
					newResp.Devices = append(newResp.Devices, &pluginapi.Device{
						ID:     dev.ID,
						Health: pluginapi.Healthy,
					})
				}
				
				if err := stream.Send(newResp); err != nil {
					klog.Errorf("Failed to send updated device list: %v", err)
					return err
				}
			} else {
				// Send unhealthy status for affected devices
				// This is simplified - in reality you'd identify specific unhealthy devices
			}
			
			time.Sleep(30 * time.Second)
		}
	}
}

func (gpudp *GPUDevicePlugin) Allocate(ctx context.Context, reqs *pluginapi.AllocateRequest) (*pluginapi.AllocateResponse, error) {
	klog.V(1).Infof("GPU device plugin: Allocate called")

	resp := &pluginapi.AllocateResponse{
		ContainerResponses: make([]*pluginapi.ContainerAllocateResponse, 0, len(reqs.ContainerRequests)),
	}

	for _, req := range reqs.ContainerRequests {
		containerResp := &pluginapi.ContainerAllocateResponse{}

		// Add GPU devices to container
		for _, id := range req.DevicesIDs {
			if _, exists := gpudp.devices[id]; !exists {
				return nil, fmt.Errorf("invalid device ID requested: %s", id)
			}

			// Add device node
			devicePath := fmt.Sprintf("/dev/nvidia%d", len(containerResp.Devices))
			containerResp.Devices = append(containerResp.Devices, &pluginapi.DeviceSpec{
				HostPath:      devicePath,
				ContainerPath: devicePath,
				Permissions:   "rw",
			})

			// Add environment variable to identify GPU
			if containerResp.Envs == nil {
				containerResp.Envs = make(map[string]string)
			}
			containerResp.Envs[fmt.Sprintf("CUDA_VISIBLE_DEVICES_%s", id)] = strconv.Itoa(len(containerResp.Envs))
		}

		resp.ContainerResponses = append(resp.ContainerResponses, containerResp)
	}

	return resp, nil
}

func (gpudp *GPUDevicePlugin) PreStartContainer(ctx context.Context, r *pluginapi.PreStartContainerRequest) (*pluginapi.PreStartContainerResponse, error) {
	return &pluginapi.PreStartContainerResponse{}, nil
}