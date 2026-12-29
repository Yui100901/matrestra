package domain

import (
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

func Steps() []api.StepSpec {
	text := func(name, label string) api.GraphPort {
		return api.GraphPort{Name: name, Label: label, Kind: "text", Required: true}
	}
	location := []api.GraphPort{
		text("project", "项目标识"), text("target", "部署目标标识@修订"),
		{Name: "platform", Label: "镜像平台", Kind: "select", Required: true, Options: []string{"linux/amd64", "linux/arm64"}},
	}
	image := text("image", "本机镜像摘要")
	manifest := text("manifest", "私库清单摘要")
	archive := text("package", "镜像导出记录")
	var specs []api.StepSpec
	add := func(kind, title string, out api.GraphPort, in ...api.GraphPort) {
		permissions := []string{"containers.image", "delivery.artifacts", "projects.automate", "ssh.use", "vault.use"}
		if kind == "dockerfile" {
			permissions = append(permissions, "delivery.build")
		}
		specs = append(specs, api.StepSpec{
			Type: "containers." + kind, Title: title, Provider: "containers", Version: 1, Timeout: 300, Recovery: "query",
			Permissions: permissions,
			Inputs:      append(location, in...), Outputs: []api.GraphPort{out},
		})
	}
	add("build", "从可执行原件构建镜像", image, api.GraphPort{Name: "artifact", Label: "可执行文件", Kind: "artifact", Required: true})
	add("dockerfile", "从目录原件构建 Dockerfile 镜像", image,
		api.GraphPort{Name: "artifact", Label: "目录产物", Kind: "artifact", Required: true},
		text("context", "上下文目录"), text("dockerfile", "Dockerfile 相对路径"))
	add("record", "登记构建镜像版本", image, text("product", "镜像产物名称@修订"), image,
		api.GraphPort{Name: "manifest", Label: "同次推送的私库摘要", Kind: "text"})
	add("push", "推送固定镜像到私库", manifest, image, text("tag", "发布标签"))
	add("pull", "按摘要拉取私库镜像", image, manifest)
	add("export", "导出镜像", archive, image)
	add("import", "导入项目镜像", image, archive)
	add("deploy", "部署隔离测试容器", text("container", "已核验的容器标识"), image, text("name", "新容器名称"))
	compose := []api.GraphPort{text("definition", "固定清单编号")}
	for n := 1; n <= 16; n++ {
		compose = append(compose, api.GraphPort{Name: "image" + strconv.Itoa(n), Label: "服务 " + strconv.Itoa(n) + " 镜像摘要", Kind: "text", Required: n == 1})
	}
	add("compose", "发布 Compose 服务栈", text("release", "服务栈发布记录"), compose...)
	specs[len(specs)-1].Permissions = append(specs[len(specs)-1].Permissions, "containers.control")
	return specs
}

func Location(project, target string) (api.ContainerTarget, bool) {
	id, v, ok := strings.Cut(target, "@")
	n, err := strconv.ParseInt(v, 10, 64)
	if !ok || project == "" || id == "" || err != nil || n < 1 || strconv.FormatInt(n, 10) != v {
		return api.ContainerTarget{}, false
	}
	return api.ContainerTarget{ProjectID: project, TargetID: id, Revision: n}, true
}

func Outputs(o api.ContainerOperation) []api.GraphValue {
	if o.State != "success" {
		return nil
	}
	switch o.Kind {
	case "push":
		return []api.GraphValue{{Name: "manifest", Value: o.Manifest}}
	case "export":
		return []api.GraphValue{{Name: "package", Value: o.ID}}
	case "compose":
		return []api.GraphValue{{Name: "release", Value: o.ID}}
	case "deploy":
		return []api.GraphValue{{Name: "container", Value: o.ContainerID}}
	case "pull", "build", "dockerfile", "import", "record":
		return []api.GraphValue{{Name: "image", Value: o.Image}}
	}
	return nil
}
