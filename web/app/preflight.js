// 执行前检查：只消费服务端返回的十项 PreflightItem。
// 状态 → 文案 / 图标 / 色调的映射是纯函数 formatPreflightItem()，
// 可直接单测（见 web/app/preflight.test.mjs，node --test 可跑）。
// 阻塞原因一律逐字使用 API 的 reason，前端不重写、不推断支持状态。

const PREFLIGHT_KEYS = [
  'pinned-binary',
  'plugin',
  'skills',
  'agents',
  'route-hook',
  'models',
  'openspec',
  'credentials',
  'budget',
  'reviewer'
];
const PREFLIGHT_KEY_LABELS = {
  'pinned-binary': '固定二进制',
  plugin: '插件',
  skills: '技能',
  agents: '代理',
  'route-hook': '路由钩子',
  models: '模型映射',
  openspec: 'OpenSpec 绑定',
  credentials: '凭据',
  budget: '预算',
  reviewer: '独立评审'
};
const PREFLIGHT_STATUS = {
  supported: {text: '已支持', tone: 'success', icon: 'check'},
  blocked: {text: '已阻塞', tone: 'error', icon: 'alert'},
  needs_approval: {text: '需批准', tone: 'warn', icon: 'pending-approval'},
  unverified: {text: '未验证', tone: 'muted', icon: 'help'}
};

function formatPreflightItem(item){
  const key=String(item?.key||'');
  const status=Object.prototype.hasOwnProperty.call(PREFLIGHT_STATUS,item?.status)?String(item.status):'unverified';
  const view=PREFLIGHT_STATUS[status];
  const raw=item?.reason;
  const reason=raw==null||String(raw).trim()===''?'未提供原因':String(raw);
  return {key,label:PREFLIGHT_KEY_LABELS[key]||key||'未命名检查',status,statusText:view.text,tone:view.tone,icon:view.icon,reason,evidence:item?.evidence||{}};
}
function orderPreflightItems(items){
  const list=(Array.isArray(items)?items:[]).filter(Boolean);
  const rank=key=>{const i=PREFLIGHT_KEYS.indexOf(String(key||''));return i<0?PREFLIGHT_KEYS.length:i};
  return [...list].sort((a,b)=>{
    const ka=String(a?.key||''),kb=String(b?.key||'');
    return rank(ka)-rank(kb)||ka.localeCompare(kb);
  });
}
function preflightStatusHTML(item){
  const view=formatPreflightItem(item);
  return `<span class="preflight-state" data-tone="${escapeHTML(view.tone)}">${huiIcon(view.icon,'preflight-state-icon')}${escapeHTML(view.statusText)}</span>`;
}
function preflightItemHTML(item){
  const view=formatPreflightItem(item);
  return `<li class="preflight-item" data-preflight-key="${escapeHTML(view.key)}"><div class="preflight-item-head"><span class="preflight-item-label">${escapeHTML(view.label)}</span>${preflightStatusHTML(view)}</div><p class="preflight-item-reason">${escapeHTML(view.reason)}</p></li>`;
}
function preflightSectionHTML(){
  return `<section class="pa-sec preflight-sec" data-preflight-section><div class="pa-sec-h"><div><h3>执行前检查</h3><p>按当前项目与仓库核对运行时能力；未验证的项不会显示为已支持。</p></div><button type="button" class="button ghost small" data-preflight-refresh>${huiIcon('refresh')}重新检查</button></div><div id="preflightPanel" class="preflight-panel" data-preflight-panel aria-live="polite"><p class="preflight-hint">进入项目配置后自动读取服务端结果，也可点「重新检查」刷新。</p></div></section>`;
}
function hydratePreflight(root){
  if(root)globalThis.AgentFlowHarnessIcons?.hydrate?.(root);
}
let preflightSeq=0;
async function preflightTarget(projectId){
  try{
    const direct=await api(`/api/preflight?projectId=${encodeURIComponent(projectId)}`,{silent:true});
    if(Array.isArray(direct?.items))return direct;
  }catch(e){
    const message=`${e?.code||''} ${e?.message||''}`;
    if(!/\bHTTP 400\b|\bHTTP 404\b|projectId|repositoryId is required/i.test(message))throw e;
  }
  const repos=await api(`/api/repositories?projectId=${encodeURIComponent(projectId)}`,{silent:true});
  const list=Array.isArray(repos)?repos:(Array.isArray(repos?.items)?repos.items:[]);
  // This endpoint returns all visible repositories on some builds; never pick
  // another project's repo just because it happened to come first.
  const repo=list.find(r=>r?.id&&r.projectId===projectId)
    ||(state?.data?.repositories||[]).find(r=>r?.id&&r.projectId===projectId)
    ||(list.length===1&&list[0]?.id?list[0]:null);
  if(!repo?.id)return {items:[],missingRepository:true};
  return api(`/api/preflight?repositoryId=${encodeURIComponent(repo.id)}`,{silent:true});
}
async function renderPreflightPanel({force=false}={}){
  const host=typeof document!=='undefined'?document.querySelector('#preflightPanel'):null;
  if(!host)return;
  const projectId=String(state?.projectAdminDetailId||'');
  if(!projectId||projectId==='new'){
    host.innerHTML='<p class="preflight-hint">保存项目后可检查执行前能力。</p>';
    return;
  }
  if(!force&&host.dataset.loaded==='1'&&host.dataset.projectFor===projectId)return;
  const seq=++preflightSeq;
  delete host.dataset.loaded;
  host.dataset.projectFor=projectId;
  host.innerHTML=`<p class="preflight-hint">${huiIcon('arc-spinner')}正在读取服务端检查结果…</p>`;
  hydratePreflight(host);
  try{
    const data=await preflightTarget(projectId);
    if(seq!==preflightSeq)return;
    if(data?.missingRepository){
      host.innerHTML='<p class="preflight-hint">当前项目还没有绑定代码仓库，无法检查。请先在「代码仓库」中添加。</p>';
      return;
    }
    const items=orderPreflightItems(data?.items);
    host.innerHTML=items.length
      ?`<ul class="preflight-items">${items.map(preflightItemHTML).join('')}</ul>`
      :'<p class="preflight-hint">服务端未返回检查项。</p>';
    host.dataset.loaded='1';
    hydratePreflight(host);
  }catch(e){
    if(seq!==preflightSeq)return;
    host.innerHTML=`<div class="preflight-error" role="alert">${escapeHTML(e?.message||'检查失败')}</div>`;
  }
}
if(typeof document!=='undefined'){
  document.addEventListener('click',e=>{
    if(e.target instanceof Element&&e.target.closest('[data-preflight-refresh]'))void renderPreflightPanel({force:true});
  });
}
