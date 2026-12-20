package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"homestead/internal/accel"
	"homestead/internal/docker"
	"homestead/internal/imageref"
)

// PortMapping publishes one container port on a host port. Host ports
// stay unique across the stack; container ports repeat freely across
// services.
type PortMapping struct {
	Host      int
	Container int
}

// VolumeMapping binds one host path into a container path: absolute
// both ends, read-only where the app must not write. Sources resolve
// from class assignments at the caller's layer (S142/S155) — the
// generator never guesses host layout.
type VolumeMapping struct {
	Source   string
	Target   string
	ReadOnly bool
	// Tmpfs renders a memory-backed mount for an ephemeral path:
	// no source, no persistence, and no anonymous Docker volume.
	Tmpfs bool
	// TmpfsBytes caps the tmpfs size (default defaultTmpfsBytes).
	TmpfsBytes int64
}

// defaultTmpfsBytes bounds ephemeral mounts at 256 MiB so a runaway
// writer cannot exhaust host memory.
const defaultTmpfsBytes int64 = 256 << 20

// NetworkAttachment joins one network: external Homestead networks
// (edge, platform) attach by name, while an empty set leaves services
// on the Compose default. Which networks serve an app is a planning
// decision (S154); generation only renders it.
type NetworkAttachment struct {
	Name     string
	External bool
}

// ServiceGeneration carries per-service wiring the manifest cannot
// know: published ports and volume bindings. Environment and secrets
// belong to configuration (S157), never here.
type ServiceGeneration struct {
	Service string
	Ports   []PortMapping
	Volumes []VolumeMapping
	// GPU is the host acceleration granted to this service (ADR-064);
	// the zero value and accel.None grant nothing.
	GPU accel.Acceleration
}

// Generation scopes one render: service wiring plus network
// attachments. Manifest identity, images, and requirements come from
// the manifest itself.
type Generation struct {
	Networks []NetworkAttachment
	// EdgeServices, when non-nil, limits the homestead-edge network in
	// Networks to the named services (the routed ones, S249): data
	// services such as databases keep the package network only. Nil
	// attaches every network to every service.
	EdgeServices map[string]bool
	Services     []ServiceGeneration
	// RouteHosts maps a routed service to the hostname of its edge route.
	// It fills RouteHostToken in that service's manifest environment, so a
	// package can trust the name the edge serves it under (Nextcloud's
	// trusted domains).
	RouteHosts map[string]string
	// RouteNames maps a routed service to every local name its edge route
	// answers on: the host and its derived mDNS name (S313). It fills
	// RouteNamesToken, space-separated.
	RouteNames map[string][]string
	// RoutePaths maps a service served by path (ADR-044) to its path,
	// without the trailing slash. It fills RoutePathToken, and
	// RouteURLToken becomes https://<route host><path>.
	RoutePaths map[string]string
	// PublicHosts maps a routed service to its public hostname when the
	// app is published on the tunnel at a name of its own (S407). It
	// fills AppURLToken; a service with no entry gets its local address.
	PublicHosts map[string]string
}

// RouteHostToken in a service environment value is replaced with the
// hostname of the route that serves the service (the variable is left out
// when no route does). Only services that
// expose an endpoint may use it.
const RouteHostToken = "{{route_host}}"

// RouteNamesToken is replaced with every local name of the route that
// serves the service, space-separated: <app>.lan and <app>.local (S313).
// Like RouteHostToken, the variable is left out when no route serves it.
const RouteNamesToken = "{{route_names}}"

// RoutePathToken is replaced with the app's path without its trailing
// slash (/apps/nextcloud) for a package served by path (ADR-044), and
// with nothing for a host package.
const RoutePathToken = "{{route_path}}"

// RouteURLToken is replaced with the app's address: https://<route
// host><route path>, e.g. https://homestead.lan/apps/nextcloud.
const RouteURLToken = "{{route_url}}"

// AppURLToken is replaced with the address the app should build its own
// links on (S407): https://<public hostname> once the app is published
// at a public name of its own, else the same as RouteURLToken. Apps that
// take a single base URL (Mealie's BASE_URL, Vaultwarden's DOMAIN) use
// it so a sign-in that starts on the public name returns there. Apps
// served by path keep the local base URL (see docs/DEFERRED.md).
const AppURLToken = "{{app_url}}"

// routeTokens lists every token a service environment value may carry.
var routeTokens = []string{RouteHostToken, RouteNamesToken, RoutePathToken, RouteURLToken, AppURLToken}

func usesRouteToken(value string) bool {
	for _, token := range routeTokens {
		if strings.Contains(value, token) {
			return true
		}
	}
	return false
}

// RenderRouteTokens fills every route token in value. public is the
// app's public hostname, or "" while it has none.
func RenderRouteTokens(value, host string, names []string, path, public string) string {
	if len(names) == 0 {
		names = []string{host}
	}
	appURL := "https://" + host + path
	if public != "" {
		appURL = "https://" + public
	}
	value = strings.ReplaceAll(value, AppURLToken, appURL)
	value = strings.ReplaceAll(value, RouteURLToken, "https://"+host+path)
	value = strings.ReplaceAll(value, RoutePathToken, path)
	value = strings.ReplaceAll(value, RouteHostToken, host)
	return strings.ReplaceAll(value, RouteNamesToken, strings.Join(names, " "))
}

// validate checks generation against the manifest: known services
// only, sane ports and volumes, known networks, no duplicates.
func (g Generation) validate(manifest Manifest) error {
	known := map[string]bool{}
	for _, service := range manifest.Services {
		known[service.Name] = true
	}
	seenServices := map[string]bool{}
	hostPorts := map[int]bool{}
	for i := range g.Services {
		spec := &g.Services[i]
		if !known[spec.Service] {
			return fmt.Errorf("catalog: unknown service %q", spec.Service)
		}
		if seenServices[spec.Service] {
			return fmt.Errorf("catalog: duplicate service %q", spec.Service)
		}
		seenServices[spec.Service] = true
		for _, port := range spec.Ports {
			if port.Host < 1 || port.Host > 65535 || port.Container < 1 || port.Container > 65535 {
				return fmt.Errorf("catalog: service %q ports must be 1-65535", spec.Service)
			}
			if hostPorts[port.Host] {
				return fmt.Errorf("catalog: duplicate host port %d", port.Host)
			}
			hostPorts[port.Host] = true
		}
		seenTargets := map[string]bool{}
		for _, volume := range spec.Volumes {
			if !volume.Tmpfs && (volume.Source == "" || volume.Source[0] != '/') {
				return fmt.Errorf("catalog: service %q volume source must be absolute", spec.Service)
			}
			if volume.Target == "" || volume.Target[0] != '/' {
				return fmt.Errorf("catalog: service %q volume target must be absolute", spec.Service)
			}
			if seenTargets[volume.Target] {
				return fmt.Errorf("catalog: service %q duplicate target %q", spec.Service, volume.Target)
			}
			seenTargets[volume.Target] = true
		}
	}
	seenNetworks := map[string]bool{}
	for _, network := range g.Networks {
		if network.Name == "" {
			return fmt.Errorf("catalog: network names must not be empty")
		}
		if seenNetworks[network.Name] {
			return fmt.Errorf("catalog: duplicate network %q", network.Name)
		}
		seenNetworks[network.Name] = true
	}
	return nil
}

// composeVolume renders one bind in long syntax: self-documenting for
// owners reading generated files.
type composeVolume struct {
	Type     string        `yaml:"type"`
	Source   string        `yaml:"source,omitempty"`
	Target   string        `yaml:"target"`
	ReadOnly bool          `yaml:"read_only,omitempty"`
	Bind     *composeBind  `yaml:"bind,omitempty"`
	Tmpfs    *composeTmpfs `yaml:"tmpfs,omitempty"`
}

// composeBind refuses implicit host directory creation: a missing
// source (unmounted storage) must fail the start instead of silently
// writing app data onto the root disk (ADR-013).
type composeBind struct {
	CreateHostPath bool `yaml:"create_host_path"`
}

// composeTmpfs sizes an ephemeral mount in bytes.
type composeTmpfs struct {
	Size int64 `yaml:"size"`
}

// composeService renders one service with Homestead conventions:
// deterministic container names, restart unless stopped, and only the
// sections generation was told about.
type composeService struct {
	Image      string   `yaml:"image"`
	Container  string   `yaml:"container_name"`
	Restart    string   `yaml:"restart"`
	Entrypoint []string `yaml:"entrypoint,omitempty"`
	Command    []string `yaml:"command,omitempty"`
	// Environment carries plain manifest variables and the in-container
	// PATHS of secret files; never a secret value (ADR-021).
	Environment map[string]string  `yaml:"environment,omitempty"`
	Secrets     []composeSecretRef `yaml:"secrets,omitempty"`
	Ports       []string           `yaml:"ports,omitempty"`
	Volumes     []composeVolume    `yaml:"volumes,omitempty"`
	// Devices and GroupAdd carry VAAPI/QSV render nodes and their numeric
	// host groups; Deploy carries the NVIDIA reservation (ADR-064).
	Devices  []string       `yaml:"devices,omitempty"`
	GroupAdd []string       `yaml:"group_add,omitempty"`
	Deploy   *composeDeploy `yaml:"deploy,omitempty"`
	Networks []string       `yaml:"networks,omitempty"`
	// Healthcheck and DependsOn order startup on a dependency's
	// readiness (S516).
	Healthcheck *composeHealthcheck             `yaml:"healthcheck,omitempty"`
	DependsOn   map[string]composeDependsOnCond `yaml:"depends_on,omitempty"`
	// SecurityOpt carries no-new-privileges:true by default (S551).
	SecurityOpt []string `yaml:"security_opt,omitempty"`
	// CapDrop is [ALL] and CapAdd the manifest's add-back list (S557).
	CapDrop []string `yaml:"cap_drop,omitempty"`
	CapAdd  []string `yaml:"cap_add,omitempty"`
}

type composeHealthcheck struct {
	Test        []string `yaml:"test"`
	Interval    string   `yaml:"interval,omitempty"`
	Timeout     string   `yaml:"timeout,omitempty"`
	Retries     int      `yaml:"retries,omitempty"`
	StartPeriod string   `yaml:"start_period,omitempty"`
}

type composeDependsOnCond struct {
	Condition string `yaml:"condition"`
}

type composeDeploy struct {
	Resources composeResources `yaml:"resources"`
}

type composeResources struct {
	Reservations composeReservations `yaml:"reservations"`
}

type composeReservations struct {
	Devices []composeDeviceReservation `yaml:"devices"`
}

type composeDeviceReservation struct {
	Driver       string   `yaml:"driver"`
	Count        string   `yaml:"count"`
	Capabilities []string `yaml:"capabilities"`
}

// applyGPU wires acceleration into a compose service: render nodes plus
// numeric groups for VAAPI/QSV, a device reservation for NVIDIA.
// compute services on AMD also get /dev/kfd and its group (S514).
func applyGPU(rendered *composeService, gpu accel.Acceleration, use string) {
	switch gpu.Kind {
	case accel.NVENC:
		rendered.Deploy = &composeDeploy{Resources: composeResources{Reservations: composeReservations{
			Devices: []composeDeviceReservation{{
				Driver: "nvidia", Count: "all",
				Capabilities: []string{"gpu", "video", "compute", "utility"},
			}},
		}}}
	case accel.VAAPI, accel.QSV:
		devices := append([]string(nil), gpu.Devices...)
		sort.Strings(devices)
		gids := append([]uint32(nil), gpu.GIDs...)
		if use == GPUCompute && gpu.Kind == accel.VAAPI && gpu.KFD != "" {
			devices = append(devices, gpu.KFD)
			gids = append(gids, gpu.KFDGID)
		}
		for _, device := range devices {
			rendered.Devices = append(rendered.Devices, device+":"+device)
		}
		sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })
		for i, gid := range gids {
			if i > 0 && gid == gids[i-1] {
				continue
			}
			rendered.GroupAdd = append(rendered.GroupAdd, strconv.FormatUint(uint64(gid), 10))
		}
	}
}

// composeNetwork renders one top-level network: external Homestead
// networks attach by name, project-scoped ones declare empty for
// Compose to create.
type composeNetwork struct {
	External bool `yaml:"external,omitempty"`
}

// composeSecret is one top-level secret: a relative file source, so the
// stack directory stays relocatable and valid without Homestead.
type composeSecret struct {
	File string `yaml:"file"`
}

// composeFile is the rendered document root.
type composeFile struct {
	Name     string                    `yaml:"name"`
	Services map[string]composeService `yaml:"services"`
	Networks map[string]composeNetwork `yaml:"networks,omitempty"`
	Secrets  map[string]composeSecret  `yaml:"secrets,omitempty"`
}

// StackFiles is the generation outcome: the Compose document plus the
// S074 stack value addressing it.
type StackFiles struct {
	ComposeYAML string
	Stack       docker.Stack
	// SecretFiles names the secret files the document references
	// (metadata only); WriteStack materializes them from the store.
	SecretFiles []SecretFile
	// EntrypointScripts names the supervisor scripts a document mounts
	// (S342); WriteStack writes them beside compose.yaml.
	EntrypointScripts []EntrypointScript
	// Images lists the service images the stack runs, in service order
	// (S279 uses it to find locally built craft images).
	Images []string
}

// Generate renders inspectable Compose artifacts from a manifest plus
// generation inputs: images from the manifest, everything positional
// from the caller. Output is deterministic — sorted services — with a
// provenance header naming package, version, and generator.
func Generate(manifest Manifest, generation Generation) (StackFiles, error) {
	if err := manifest.Validate(); err != nil {
		return StackFiles{}, err
	}
	if err := generation.validate(manifest); err != nil {
		return StackFiles{}, err
	}
	images := map[string]string{}
	gpuServices := map[string]string{}
	for _, service := range manifest.Services {
		images[service.Name] = service.Image
		gpuServices[service.Name] = service.GPU
	}
	byService := map[string]ServiceGeneration{}
	for _, spec := range generation.Services {
		byService[spec.Service] = spec
	}
	var names []string
	commands := map[string][]string{}
	for _, service := range manifest.Services {
		names = append(names, service.Name)
		commands[service.Name] = service.Command
	}
	sort.Strings(names)
	document := composeFile{Name: manifest.Name, Services: map[string]composeService{}}
	var serviceNetworks []string
	for _, network := range generation.Networks {
		serviceNetworks = append(serviceNetworks, network.Name)
	}
	for _, name := range names {
		rendered := composeService{
			Image:     images[name],
			Container: manifest.Name + "-" + name,
			Restart:   "unless-stopped",
			Command:   commands[name],
		}
		if spec, ok := byService[name]; ok {
			for _, port := range spec.Ports {
				rendered.Ports = append(rendered.Ports, fmt.Sprintf("%d:%d", port.Host, port.Container))
			}
			for _, volume := range spec.Volumes {
				entry := composeVolume{
					Type: "bind", Source: volume.Source, Target: volume.Target, ReadOnly: volume.ReadOnly,
					Bind: &composeBind{CreateHostPath: false},
				}
				if volume.Tmpfs {
					size := volume.TmpfsBytes
					if size <= 0 {
						size = defaultTmpfsBytes
					}
					entry = composeVolume{Type: "tmpfs", Target: volume.Target, Tmpfs: &composeTmpfs{Size: size}}
				}
				rendered.Volumes = append(rendered.Volumes, entry)
			}
			switch gpuServices[name] {
			case GPUVideo:
				applyGPU(&rendered, spec.GPU, GPUVideo)
			case GPUCompute:
				// A compute service runs the vendor's image variant (S514);
				// a vendor without one keeps the base image and gets nothing.
				if variant, ok := manifestService(manifest, name).GPUImageFor(spec.GPU.Kind); ok {
					rendered.Image = variant
					applyGPU(&rendered, spec.GPU, GPUCompute)
				}
			}
		}
		rendered.SecurityOpt = mergeSecurityOpt(rendered.SecurityOpt, manifestService(manifest, name).NoNewPrivilegesOn())
		if svc := manifestService(manifest, name); svc.DropCapabilitiesOn() {
			rendered.CapDrop = []string{"ALL"}
			rendered.CapAdd = mergeCapAdd(rendered.CapAdd, svc.AddedCapabilities())
		}
		rendered.Environment, rendered.Secrets = serviceSecretWiring(manifest, name)
		if svc := manifestService(manifest, name); svc.Healthcheck != nil || len(svc.DependsOn) > 0 {
			if h := svc.Healthcheck; h != nil {
				rendered.Healthcheck = &composeHealthcheck{Test: h.Test, Interval: h.Interval, Timeout: h.Timeout, Retries: h.Retries, StartPeriod: h.StartPeriod}
			}
			if len(svc.DependsOn) > 0 {
				rendered.DependsOn = map[string]composeDependsOnCond{}
				for _, dep := range svc.DependsOn {
					rendered.DependsOn[dep] = composeDependsOnCond{Condition: "service_healthy"}
				}
			}
		}
		if serviceEntrypoint(manifest, name) != nil {
			rendered.Entrypoint = []string{EntrypointName}
			args := append([]string{}, serviceEntrypoint(manifest, name)...)
			args = append(args, commands[name]...)
			rendered.Command = args
			rendered.Volumes = append(rendered.Volumes, composeVolume{
				Type: "bind", Source: "./" + EntrypointFile(name), Target: EntrypointName, ReadOnly: true,
				Bind: &composeBind{CreateHostPath: false},
			})
		}
		for key, value := range rendered.Environment {
			if usesRouteToken(value) {
				host := generation.RouteHosts[name]
				if host == "" {
					// No route serves this service: there is no name to trust.
					delete(rendered.Environment, key)
					continue
				}
				rendered.Environment[key] = RenderRouteTokens(value, host, generation.RouteNames[name],
					generation.RoutePaths[name], generation.PublicHosts[name])
			}
		}
		for _, network := range serviceNetworks {
			if network == docker.NetworkEdge && generation.EdgeServices != nil && !generation.EdgeServices[name] {
				continue
			}
			rendered.Networks = append(rendered.Networks, network)
		}
		document.Services[name] = rendered
	}
	if len(generation.Networks) > 0 {
		document.Networks = map[string]composeNetwork{}
		for _, network := range generation.Networks {
			entry := composeNetwork{}
			if network.External {
				entry.External = true
			}
			document.Networks[network.Name] = entry
		}
	}
	secretFiles := SecretFilesFor(manifest)
	if len(secretFiles) > 0 {
		document.Secrets = map[string]composeSecret{}
		for _, f := range secretFiles {
			document.Secrets[f.Key] = composeSecret{File: "./" + SecretsDirName + "/" + f.Key}
		}
	}
	var body strings.Builder
	fmt.Fprintf(&body, "# Generated by Homestead (S153) from %s %s. Inspect freely;\n# regeneration overwrites, so hand edits belong in later slices, not here.\n", manifest.Name, manifest.Version)
	encoder := yaml.NewEncoder(&body)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return StackFiles{}, fmt.Errorf("catalog: render compose: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return StackFiles{}, fmt.Errorf("catalog: render compose: %w", err)
	}
	return StackFiles{
		ComposeYAML: body.String(),
		Stack: docker.Stack{
			Name: manifest.Name, Dir: docker.DirFor(manifest.Name),
			Services: names, Enabled: true,
		},
		SecretFiles:       secretFiles,
		EntrypointScripts: EntrypointScriptsFor(manifest),
		Images:            stackImages(manifest),
	}, nil
}

// NoNewPrivilegesOpt is the compose security_opt every generated service
// carries unless its manifest opts out (S551, G-7).
const NoNewPrivilegesOpt = "no-new-privileges:true"

// mergeSecurityOpt adds NoNewPrivilegesOpt to an existing security_opt
// list when on, skipping a list that already sets no-new-privileges; when
// off it removes any no-new-privileges entry.
func mergeSecurityOpt(existing []string, on bool) []string {
	var out []string
	has := false
	for _, opt := range existing {
		if strings.HasPrefix(opt, "no-new-privileges") {
			has = true
			if !on {
				continue
			}
		}
		out = append(out, opt)
	}
	if on && !has {
		out = append(out, NoNewPrivilegesOpt)
	}
	return out
}

// mergeCapAdd appends add to an existing cap_add list, skipping names
// already present (S557).
func mergeCapAdd(existing, add []string) []string {
	out := append([]string(nil), existing...)
	for _, c := range add {
		dup := false
		for _, o := range out {
			dup = dup || o == c
		}
		if !dup {
			out = append(out, c)
		}
	}
	return out
}

// serviceEntrypoint returns the image entrypoint a service must declare
// to be supervised (S342): non-nil only when the service exports a
// secret value into its environment.
func serviceEntrypoint(manifest Manifest, service string) []string {
	for _, decl := range manifest.Secrets {
		for _, c := range decl.Consumers {
			if c.Service == service && c.Export {
				for _, svc := range manifest.Services {
					if svc.Name == service {
						return svc.Entrypoint
					}
				}
			}
		}
	}
	return nil
}

// serviceSecretWiring renders one service's environment (plain manifest
// variables plus secret file paths) and its secret references.
func serviceSecretWiring(manifest Manifest, service string) (map[string]string, []composeSecretRef) {
	env := map[string]string{}
	for _, svc := range manifest.Services {
		if svc.Name == service {
			for k, v := range svc.Environment {
				env[k] = v
			}
		}
	}
	if value, ok := PostgresDataEnv(manifest, service); ok {
		if _, set := env["PGDATA"]; !set {
			env["PGDATA"] = value
		}
	}
	var secrets []composeSecretRef
	seen := map[string]bool{}
	for _, decl := range manifest.Secrets {
		for _, c := range decl.Consumers {
			if c.Service != service {
				continue
			}
			key := secretKey(service, decl.Name)
			if c.Path == "" {
				env[c.Env] = c.value(key)
			}
			if !seen[key] {
				seen[key] = true
				secrets = append(secrets, c.ref(key))
			}
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return secrets[i].Key < secrets[j].Key })
	if len(env) == 0 {
		env = nil
	}
	return env, secrets
}

// WriteStack writes generated artifacts under dir: compose.yaml, plus
// the 0600 secret files the document references, resolved from the
// secret store (S266, ADR-021). A nil source is only valid for stacks
// without secrets. Secret files land before compose.yaml, so a missing
// secret fails before any reference to it exists.
func WriteStack(dir string, files StackFiles, secrets SecretStore) error {
	if err := files.Stack.Validate(); err != nil {
		return err
	}
	defer lockStackDir(dir)()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("catalog: stack dir: %w", err)
	}
	if err := WriteSecretFiles(dir, files.SecretFiles, secrets); err != nil {
		return err
	}
	if err := writeEntrypointScripts(dir, files.EntrypointScripts); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(files.ComposeYAML), 0o644); err != nil {
		return fmt.Errorf("catalog: write compose.yaml: %w", err)
	}
	return nil
}

// writeEntrypointScripts writes one supervisor per exporting service.
// Scripts are 0755 and hold paths, never values (S342).
func writeEntrypointScripts(dir string, scripts []EntrypointScript) error {
	for _, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, script.File), []byte(script.Body), 0o755); err != nil { // #nosec G306 -- entrypoint scripts must be executable and hold paths, never values (S342)
			return fmt.Errorf("catalog: write %s: %w", script.File, err)
		}
	}
	return nil
}

// stackImages lists the manifest's service images in manifest order.
func stackImages(manifest Manifest) []string {
	images := make([]string, 0, len(manifest.Services))
	for _, service := range manifest.Services {
		images = append(images, service.Image)
	}
	return images
}

// manifestService returns the named service (zero value when absent).
func manifestService(manifest Manifest, name string) Service {
	for _, service := range manifest.Services {
		if service.Name == name {
			return service
		}
	}
	return Service{}
}

// postgresLegacyData is the data mount the older postgres images expect.
const postgresLegacyData = "/var/lib/postgresql/data"

// PostgresDataEnv returns the PGDATA value a postgres database service
// needs (ADR-070). Official postgres images from 18 on default PGDATA to
// /var/lib/postgresql/<major>/docker and refuse to start when
// /var/lib/postgresql/data is a mount, even an empty one. A service that
// keeps its data mount at /var/lib/postgresql/data therefore sets PGDATA
// there explicitly once its image is 18 or newer. ok is false for every
// other service.
func PostgresDataEnv(manifest Manifest, service string) (string, bool) {
	if manifest.Database == nil || manifest.Database.Kind != DatabasePostgres || manifest.Database.Service != service {
		return "", false
	}
	for _, svc := range manifest.Services {
		if svc.Name != service {
			continue
		}
		if !PostgresNeedsPGDATA(svc.Image) {
			return "", false
		}
		for _, data := range svc.Data {
			if !data.Ephemeral && data.Target == postgresLegacyData {
				return postgresLegacyData, true
			}
		}
	}
	return "", false
}

// PostgresNeedsPGDATA reports whether an image reference is a postgres
// image of major 18 or newer (the first numeric component of its tag).
func PostgresNeedsPGDATA(image string) bool {
	ref, err := imageref.Parse(image)
	if err != nil {
		return false
	}
	digits := ""
	for _, r := range ref.Tag {
		if r < '0' || r > '9' {
			break
		}
		digits += string(r)
	}
	major, err := strconv.Atoi(digits)
	return err == nil && major >= 18
}
