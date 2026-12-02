"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const source = fs.readFileSync(process.argv[2], "utf8");
const tmp = path.join(os.tmpdir(), `loopforge-repo-identity-${process.pid}.js`);
const escape = `function escapeHTML(v){return String(v??'').replace(/[&<>'"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;',"'":'&#39;','"':'&quot;'}[c]))}\n`;
fs.writeFileSync(tmp, `${escape}${source}\nmodule.exports={repoIdentityHTML,repoCapabilityLabel,repoIdentityPreviewBody};\n`);
const { repoIdentityHTML, repoIdentityPreviewBody } = require(tmp);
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
}, { ownerId: 7, currentId: 7 });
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
  issueSync: { state: "unverified", connector: "gongfeng", reason: "保存时未校验该仓库的同步权限" },
  pullRequests: { state: "unverified", connector: "gongfeng", reason: "保存时未校验该仓库的同步权限" },
});
assert.match(gongfeng, /工蜂/);
assert.match(gongfeng, /未验证/);
assert.doesNotMatch(gongfeng, /可用/);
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

// The compact Codeup row carries the pull-request state, so the first paint
// already shows 手动处理 instead of borrowing the issue's 待绑定.
const compactCodeup = repoIdentityHTML({
  provider: "codeup", state: "needs_binding", reason: "仓库属于阿里云 Codeup",
  pullState: "unsupported", pullReason: "Codeup MR 需要人工创建与合并",
});
assert.match(compactCodeup, /待绑定/);
assert.match(compactCodeup, /手动处理/);
assert.match(compactCodeup, /Codeup MR 需要人工创建与合并/);

// A project without an Owner has nobody who can install the credential; the
// card must not send the viewer to their own token page.
const ownerless = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
  pullRequests: { state: "needs_credentials", reason: "项目 Owner 未配置 GitHub 访问令牌" },
}, { ownerId: 0, currentId: 7, ownerKnown: true });
assert.match(ownerless, /未设置 Owner/);
assert.doesNotMatch(ownerless, /data-repo-identity-credentials/);

// A stored row with an unparseable clone URL has no provider/host, but its
// per-feature state is the failure card. The full-identity render must keep it
// instead of blanking after the compact card.
const unparseable = repoIdentityHTML({
  issueSync: { state: "unsupported", reason: "仓库克隆地址无法识别" },
  pullRequests: { state: "unsupported", reason: "仓库克隆地址无法识别" },
});
assert.match(unparseable, /未识别托管平台/);
assert.match(unparseable, /手动处理/);
assert.match(unparseable, /仓库克隆地址无法识别/);

assert.equal(repoIdentityHTML(null), "");
assert.equal(repoIdentityHTML({}), "");

// Preview sends the same parsed clone/web URL that save builds.
globalThis.parseGongfengRepoURL = (raw) => raw === "github.com/owner/repo/tree/main"
  ? { provider: "github", project: "github:owner/repo", cloneUrl: "https://github.com/owner/repo.git", webUrl: "https://github.com/owner/repo" }
  : { provider: "ssh", cloneUrl: raw, webUrl: "" };
assert.deepEqual(repoIdentityPreviewBody("platform", "github.com/owner/repo/tree/main"), {
  projectId: "platform",
  repoUrl: "github.com/owner/repo/tree/main",
  provider: "github",
  cloneUrl: "https://github.com/owner/repo.git",
  webUrl: "https://github.com/owner/repo",
  gongfengProjectId: "github:owner/repo",
});
assert.deepEqual(repoIdentityPreviewBody("platform", "git@github.com:owner/repo.git"), {
  projectId: "platform",
  repoUrl: "git@github.com:owner/repo.git",
  provider: "ssh",
  cloneUrl: "git@github.com:owner/repo.git",
});

const escaped = repoIdentityHTML({
  provider: "github", host: "github.com", path: "owner/repo",
  issueSync: { state: "needs_credentials", reason: "<img src=x onerror=alert(1)>" },
  pullRequests: { state: "needs_credentials", reason: "<script>alert(1)</script>" },
});
assert.doesNotMatch(escaped, /<img|<script/);
assert.match(escaped, /&lt;img/);
assert.match(escaped, /&lt;script&gt;/);

console.log("repo identity rendering ok");
