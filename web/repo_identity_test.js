"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const source = fs.readFileSync(process.argv[2], "utf8");
const tmp = path.join(os.tmpdir(), `loopforge-repo-identity-${process.pid}.js`);
const escape = `function escapeHTML(v){return String(v??'').replace(/[&<>'"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;',"'":'&#39;','"':'&quot;'}[c]))}\n`;
fs.writeFileSync(tmp, `${escape}${source}\nmodule.exports={repoIdentityHTML,repoCapabilityLabel};\n`);
const { repoIdentityHTML } = require(tmp);
fs.unlinkSync(tmp);

const githubAvailable = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "available", connector: "github" },
  pullRequests: { state: "available", connector: "github" },
});
assert.match(githubAvailable, /GitHub/);
assert.match(githubAvailable, /github\.com\/owner\/repo/);
assert.match(githubAvailable, /可用/);
assert.match(githubAvailable, /工单/);
assert.match(githubAvailable, /PR \/ MR/);
assert.match(githubAvailable, /Git 克隆仍使用当前仓库地址/);
assert.doesNotMatch(githubAvailable, /配置 GitHub 访问令牌/);

const githubNeedsToken = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", connector: "github", reason: "项目 Owner 未配置 GitHub 访问令牌" },
  pullRequests: { state: "needs_credentials", connector: "github", reason: "项目 Owner 未配置 GitHub 访问令牌" },
});
assert.match(githubNeedsToken, /需要访问令牌/);
assert.match(githubNeedsToken, /配置 GitHub 访问令牌/);
assert.match(githubNeedsToken, /SSH 密钥不能代替|SSH 能克隆/);

const codeup = repoIdentityHTML({
  provider: "codeup", host: "codeup.aliyun.com", path: "group/repo",
  issueSync: { state: "needs_binding", connector: "yunxiao", reason: "仓库属于阿里云 Codeup" },
  pullRequests: { state: "unsupported", reason: "Codeup MR 需要人工创建与合并" },
});
assert.match(codeup, /阿里云 Codeup/);
assert.match(codeup, /待绑定/);
assert.match(codeup, /云效绑定/);
assert.match(codeup, /不会自动同步/);
assert.doesNotMatch(codeup, /自动同步已开启/);

const manual = repoIdentityHTML({
  provider: "", host: "gitlab.com", path: "group/repo",
  issueSync: { state: "unsupported", reason: "未识别托管平台" },
  pullRequests: { state: "unsupported", reason: "未识别托管平台" },
});
assert.match(manual, /未识别托管平台/);
assert.match(manual, /手动处理/);

const gongfeng = repoIdentityHTML({
  provider: "gongfeng", host: "git.example.com", path: "group/repo",
  issueSync: { state: "available", connector: "gongfeng", reason: "工单与 PR 沿用现有工蜂连接器" },
  pullRequests: { state: "available", connector: "gongfeng", reason: "工单与 PR 沿用现有工蜂连接器" },
});
assert.match(gongfeng, /工蜂/);
assert.match(gongfeng, /可用/);
assert.match(gongfeng, /现有工蜂连接器/);
assert.doesNotMatch(gongfeng, /未识别托管平台/);
assert.doesNotMatch(gongfeng, /手动处理/);

const unverified = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "unverified", reason: "保存时未能完成 GitHub 权限校验" },
  pullRequests: { state: "unverified", reason: "保存时未能完成 GitHub 权限校验" },
});
assert.match(unverified, /未验证/);
assert.match(unverified, /未能完成 GitHub 权限校验/);
assert.doesNotMatch(unverified, /配置 GitHub 访问令牌/);

const memberView = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
  pullRequests: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
}, { ownerId: 7, currentId: 3, ownerName: "张三" });
assert.match(memberView, /项目 Owner 张三/);
assert.doesNotMatch(memberView, /data-repo-identity-credentials/);

const ownerView = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
  pullRequests: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
}, { ownerId: 7, currentId: 7, ownerName: "张三" });
assert.match(ownerView, /data-repo-identity-credentials/);
assert.doesNotMatch(ownerView, /当前登录用户不是 Owner/);

const compact = repoIdentityHTML({
  provider: "github", state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌",
}, { ownerId: 7, currentId: 7 });
assert.match(compact, /GitHub/);
assert.match(compact, /需要访问令牌/);
assert.doesNotMatch(compact, /github\.com\//);

assert.equal(repoIdentityHTML(null), "");
assert.equal(repoIdentityHTML({}), "");

const escaped = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", reason: "<img src=x onerror=alert(1)>" },
  pullRequests: { state: "needs_credentials", reason: "<script>alert(1)</script>" },
});
assert.doesNotMatch(escaped, /<img|<script/);
assert.match(escaped, /&lt;img/);
assert.match(escaped, /&lt;script&gt;/);

console.log("repo identity rendering ok");
