// Package draft compares a proposed canvas with the operator's stated
// constraints. It does not import an engine, store, credential or executor.
package draft

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

const (
	Must      = "must"
	Forbidden = "forbidden"
	Unknown   = "unknown"
	Upstream  = "upstream"
)

var terms = []struct {
	key, label string
	names      []string
}{
	{"build", "构建", []string{"构建", "编译", "打包", "build"}},
	{"deploy", "测试机部署", []string{"部署", "deploy"}},
	{"notify", "失败通知", []string{"通知", "告警", "notify"}},
	{"parallel", "并行分支", []string{"并行", "并发", "parallel"}},
	{"primary", "主产物", []string{"主产物", "主文件", "primary"}},
	{"secondary", "次产物", []string{"次产物", "副产物", "次文件", "secondary"}},
	{"wait", "等待", []string{"等待", "延时", "wait"}},
	{"publish", "发布", []string{"发布", "publish"}},
	{"production", "生产写入", []string{"生产", "线上环境", "production"}},
	{"trigger", "自动触发", []string{"自动触发", "触发器", "webhook", "定时触发"}},
	{"permission", "权限变更", []string{"授权", "提权", "改权限", "赋权"}},
	{"command", "自定义命令", []string{"执行命令", "脚本", "shell", "命令行", "命令执行"}},
}
var clauses = regexp.MustCompile(`[，。；！？,;!?\n]+|但是|然后|而是|但要|只需|仅需|并且|之后`)
var negative = regexp.MustCompile(`不要|不准|不得|不需要|无需|不再|禁止|不做|跳过|不要再|不重新|不允许|不能|不消费|不使用|不执行|不可|不向|不对|不在|\b(?:no|never|without|skip|do not)\b`)
var completed = regexp.MustCompile(`上游|已构建|已经构建|已有构建|构建已完成|upstream|already built`)
var hostName = regexp.MustCompile(`(?:主机|服务器|host)[ ：:=]*([a-z0-9][a-z0-9._-]{0,127})`)
var directory = regexp.MustCompile(`(?:^|[\s=：:]|目录|路径)(/[a-zA-Z0-9_./-]+)`)
var fixedDuration = regexp.MustCompile(`[0-9]+\s*(?:秒|分钟|小时|seconds?|minutes?)`)

type Intent struct {
	Rules             map[string]string
	Targets, Problems []string
}

func (v *Intent) set(key, rule, label string) {
	old := v.Rules[key]
	if old == rule {
		return
	}
	if old == Unknown || old == Forbidden && rule == Upstream {
		v.Rules[key] = rule
		return
	}
	if old == Upstream && rule == Forbidden {
		return
	}
	v.Problems = append(v.Problems, label+"要求冲突，请明确本入口的职责")
}

func Infer(question string) Intent {
	v := Intent{Rules: map[string]string{}, Targets: []string{}, Problems: []string{}}
	lower := strings.ToLower(question)
	// 并发布 is a conjunction followed by the verb publish.
	lower = strings.ReplaceAll(lower, "并发布", "，发布")
	for _, term := range terms {
		v.Rules[term.key] = Unknown
	}
	for _, clause := range clauses.Split(lower, -1) {
		for _, term := range terms {
			for _, word := range term.names {
				i := strings.Index(clause, word)
				if i < 0 {
					continue
				}
				before := clause[:i]
				rule := Must
				if negative.MatchString(before) || strings.HasSuffix(before, "不") || strings.HasSuffix(before, "未要求") {
					rule = Forbidden
				} else if term.key == "build" && completed.MatchString(clause) && !strings.Contains(before, "重新") {
					rule = Upstream
				}
				v.set(term.key, rule, term.label)
				break
			}
		}
	}
	if v.Rules["build"] == Unknown && (strings.Contains(lower, "上游产物") || strings.Contains(lower, "上游已生成")) {
		v.Rules["build"] = Upstream
	}
	if strings.Contains(lower, "仅部署") || strings.Contains(lower, "只部署") || strings.Contains(lower, "deploy only") {
		v.set("build", Forbidden, "构建")
	}
	if strings.Contains(lower, "只构建") || strings.Contains(lower, "仅构建") {
		v.set("deploy", Forbidden, "测试机部署")
	}
	if v.Rules["primary"] == Must && v.Rules["secondary"] == Unknown {
		v.Rules["secondary"] = Forbidden
	}
	if v.Rules["secondary"] == Must && v.Rules["primary"] == Unknown {
		v.Rules["primary"] = Forbidden
	}
	for _, term := range terms[7:] {
		if v.Rules[term.key] == Must {
			v.Problems = append(v.Problems, term.label+"不属于草稿工具范围")
		}
		v.Rules[term.key] = Forbidden
	}
	if v.Rules["notify"] == Must {
		v.Problems = append(v.Problems, "当前无已验证的失败通知步骤，请人工补齐")
	}
	if v.Rules["deploy"] == Must {
		if v.Rules["primary"] != Must && v.Rules["secondary"] != Must {
			v.Problems = append(v.Problems, "需要明确选择主产物或次产物")
		}
		if v.Rules["build"] == Unknown && !strings.Contains(lower, "已有产物") && !strings.Contains(lower, "现有产物") && !strings.Contains(lower, "上游") {
			v.Problems = append(v.Problems, "尚未说明产物是否已由上游生成")
		}
	}
	if v.Rules["build"] != Must && v.Rules["deploy"] != Must && v.Rules["wait"] != Must {
		v.Problems = append(v.Problems, "未识别可验证的操作，请明确构建、测试机部署或等待")
	}
	if v.Rules["parallel"] == Must && !(v.Rules["deploy"] == Must && v.Rules["primary"] == Must && v.Rules["secondary"] == Must) && v.Rules["wait"] != Must {
		v.Problems = append(v.Problems, "尚未明确独立分支的输入和输出")
	}
	for _, match := range hostName.FindAllStringSubmatch(lower, -1) {
		v.Targets = append(v.Targets, "主机 "+match[1])
	}
	for _, match := range directory.FindAllStringSubmatch(question, -1) {
		v.Targets = append(v.Targets, "目录 "+match[1])
	}
	if len(v.Targets) > 0 || strings.Contains(lower, "主机") || strings.Contains(lower, "目录") || strings.Contains(lower, "路径") {
		v.Problems = append(v.Problems, "须人工核对登记的测试目标、主机与目录。不能用自然语言替代目标修订")
	}
	if fixedDuration.MatchString(lower) {
		v.Problems = append(v.Problems, "指定时长需人工核对入口参数和单位")
	}
	return v
}

func (v Intent) Checklist(found map[string]bool) ([]api.AssistantRequirement, []string) {
	var items []api.AssistantRequirement
	problems := slices.Clone(v.Problems)
	for _, t := range terms {
		rule := v.Rules[t.key]
		items = append(items, api.AssistantRequirement{Key: t.key, Rule: rule, Observed: found[t.key]})
		if found[t.key] && rule != Must {
			problems = append(problems, t.label+"不在本入口获准范围内")
		}
		if !found[t.key] && rule == Must {
			problems = append(problems, "缺少"+t.label)
		}
	}
	return items, problems
}
