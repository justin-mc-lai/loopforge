// Repository add/edit drawer for the project detail page. Saves write straight
// to /api/repositories; #repositoryModal stays for its other callers.
const repoDrawerState={projectId:'',repoId:'',nameTouched:false,saving:false,returnFocus:null,branchExecutorId:''};
function repoDrawerOpen(){return !!$('#repoDrawer')?.classList.contains('open')}
function setRepoDrawerSwitch(on){const sw=$('#repoDrawerDefault');if(!sw)return;sw.classList.toggle('on',!!on);sw.setAttribute('aria-checked',String(!!on))}
function repoDrawerError(show){
  const f=$('#repoDrawerForm');if(!f)return;
  f.elements.repoUrl.classList.toggle('bad',!!show);
  $('#repoDrawerUrlError').hidden=!show;
}
function syncRepoDrawerDetect(){
  const f=$('#repoDrawerForm');if(!f)return;
  const info=parseGongfengRepoURL(f.elements.repoUrl.value),box=$('#repoDrawerDetect');
  $('#repoDrawerSSH').hidden=info?.provider!=='ssh';
  renderGitSSHMissingHint($('#repoDrawerSSHMissing'),info);
  if(!info){box.hidden=true;return}
  repoDrawerError(false);
  if(!repoDrawerState.nameTouched)f.elements.name.value=info.name;
  $('#repoDrawerDetectName').textContent=f.elements.name.value.trim()||info.name;
  $('#repoDrawerDetectPath').textContent=info.project;
  box.hidden=false;
}
let repoIdentityPreviewTimer=null,repoIdentityPreviewSeq=0;
function repoCapabilityLabel(state){return {available:'可用',needs_credentials:'需要访问令牌',needs_binding:'待绑定',unverified:'未验证',unsupported:'手动处理'}[state]||'手动处理'}
// repoIdentityOwnerContext tells the card who owns the project's GitHub
// credential. Capability reads the Owner's credential, so a member's token
// cannot fix a needs_credentials card.
function repoIdentityOwnerContext(){
  const project=(state.data.projects||[]).find(p=>p.id===repoDrawerState.projectId);
  const ownerId=Number(project?.ownerId)||0,currentId=Number(state.currentUser?.id)||0;
  const owner=(state.data.users||[]).find(u=>Number(u.id)===ownerId);
  return {ownerKnown:!!project,ownerId,currentId,ownerName:owner?.chineseName||owner?.loginName||''};
}
// repoIdentityHTML renders the server's structured capability states. It never
// inspects the URL itself: the server decides the hosting provider. The
// compact bootstrap payload has one state; the full read adds host, path and
// per-feature rows.
function repoIdentityHTML(identity,context={}){
  if(!identity||(!identity.provider&&!identity.host&&!identity.state&&!identity.issueSync?.state&&!identity.pullRequests?.state))return '';
  const provider=identity.provider==='github'?'GitHub':identity.provider==='codeup'?'阿里云 Codeup':identity.provider==='gongfeng'?'工蜂':'未识别托管平台';
  const issue=identity.issueSync||{state:identity.state,reason:identity.reason},pull=identity.pullRequests||(identity.pullState?{state:identity.pullState,reason:identity.pullReason||''}:issue);
  const badge=cap=>{
    const state=['available','needs_credentials','needs_binding','unverified','unsupported'].includes(cap.state)?cap.state:'unsupported';
    return `<span class="repo-cap-badge is-${state}">${escapeHTML(repoCapabilityLabel(state))}</span>`;
  };
  const row=(label,cap)=>`<div class="repo-cap-row"><span>${label}</span>${badge(cap)}<small>${escapeHTML(cap.reason||'')}</small></div>`;
  const head=identity.host||identity.path?`<code>${escapeHTML(identity.host||'')}${identity.path?'/'+escapeHTML(identity.path):''}</code>`:'';
  let note='',action='';
  if(identity.provider==='github'){
    note=issue.state==='available'?'工单与 PR 使用 GitHub API；Git 克隆仍使用当前仓库地址。':'GitHub API 凭据与 SSH 密钥独立；SSH 能克隆不代表能读写工单。';
    if(issue.state==='needs_credentials'){
      const ownerId=Number(context.ownerId)||0,currentId=Number(context.currentId)||0;
      if(context.ownerKnown&&!ownerId){
        note='项目未设置 Owner；请先在项目设置中指定 Owner，再由该 Owner 配置 GitHub 访问令牌。';
      }else if(ownerId&&ownerId!==currentId){
        const owner=context.ownerName?`项目 Owner ${context.ownerName}`:'项目 Owner';
        note=`GitHub 访问令牌由${owner}维护；当前登录用户不是 Owner，请让该 Owner 在自己的个人配置中配置访问令牌。`;
      }else{
        action='<button type="button" class="button ghost small" data-repo-identity-credentials>配置 GitHub 访问令牌</button>';
      }
    }
  }else if(identity.provider==='codeup'){
    note='仓库地址只能确认 Codeup，不能确定云效组织或空间。绑定后才导入工单，不会自动同步。';
    action='<button type="button" class="button ghost small" data-repo-identity-yunxiao>云效绑定</button>';
  }else if(identity.provider==='gongfeng'){
    note=issue.state==='needs_binding'?'工蜂连接器只同步带工蜂项目标识的仓库。请粘贴工蜂仓库网页地址后保存，或先把该仓库保存为工蜂仓库。':'工单与 PR 使用现有工蜂连接器；这里不需要配置 GitHub 凭据。';
  }else{
    note='未识别托管平台；工单与 PR 需手动处理。';
  }
  return `<div class="repo-cap-head"><b>${provider}</b>${head}</div>${row('工单',issue)}${row('PR / MR',pull)}<p class="repo-cap-note">${escapeHTML(note)}</p>${action?`<div class="repo-cap-actions">${action}</div>`:''}`;
}
function renderRepoIdentity(identity,error){
  const box=$('#repoDrawerIdentity');if(!box)return;
  const picker=$('#repoDrawerForm [data-github-repositories]');
  if(picker)picker.hidden=!!identity&&identity.provider!=='github';
  const html=error?`<p class="repo-cap-error">${escapeHTML(error)}</p>`:repoIdentityHTML(identity,repoIdentityOwnerContext());
  box.hidden=!html;
  box.innerHTML=html;
}
// The full identity carries host, path and per-feature reasons; bootstrap
// only carries the compact state. Load it once when an existing repository
// opens, and never on a list render.
async function loadRepoIdentity(repoId){
  const seq=++repoIdentityPreviewSeq;
  try{
    const repository=await api(`/api/repositories/${encodeURIComponent(repoId)}?includeIdentity=1`);
    if(seq===repoIdentityPreviewSeq&&repoDrawerOpen()&&repoDrawerState.repoId===repoId)renderRepoIdentity(repository.identity);
  }catch(err){/* the compact capability stays on screen */}
}
// repoIdentityPreviewBody sends the same parsed clone and web URLs the save
// path writes, so a pasted browse URL (github.com/owner/repo/tree/main)
// previews with the same identity it will save with. Gongfeng web URLs also
// carry their project id, which is what the connector selects.
function repoIdentityPreviewBody(projectId,value){
  const info=parseGongfengRepoURL(value),body={projectId,repoUrl:value,provider:info?.provider||''};
  if(info?.cloneUrl)body.cloneUrl=info.cloneUrl;
  if(info?.webUrl)body.webUrl=info.webUrl;
  if(info?.project&&!['ssh','http','https'].includes(info.provider))body.gongfengProjectId=info.project;
  return body;
}
function scheduleRepoIdentityPreview(){
  const f=$('#repoDrawerForm');if(!f)return;
  const value=f.elements.repoUrl.value.trim(),seq=++repoIdentityPreviewSeq;
  clearTimeout(repoIdentityPreviewTimer);
  if(!value){renderRepoIdentity(null);return}
  const box=$('#repoDrawerIdentity');
  if(box){box.hidden=false;box.innerHTML='<p class="repo-cap-loading">正在识别托管平台与工单能力…</p>'}
  repoIdentityPreviewTimer=setTimeout(async()=>{
    try{
      const identity=await api('/api/repositories/identity',{method:'POST',body:JSON.stringify(repoIdentityPreviewBody(repoDrawerState.projectId,value))});
      if(seq===repoIdentityPreviewSeq&&repoDrawerOpen())renderRepoIdentity(identity);
    }catch(err){
      if(seq===repoIdentityPreviewSeq&&repoDrawerOpen())renderRepoIdentity(null,err.message||'无法识别仓库能力');
    }
  },300);
}
function fillRepoBranchNaming(form,naming){
  const fields=form.elements;
  const prefix=naming?.mode==='prefix'?(naming.prefix??''):'feature/';
  const preset=Array.from(fields.workBranchPrefix.options).some(option=>option.value===prefix&&option.value!=='custom');
  fields.workBranchNamingMode.value=naming?.mode==='ai'?'ai':'prefix';
  fields.workBranchPrefix.value=preset?prefix:'custom';
  fields.workBranchCustomPrefix.value=preset?'':prefix;
  fields.workBranchPrompt.value=naming?.prompt||'';
  repoDrawerState.branchExecutorId=naming?.mode==='ai'?naming.executorId||'':'';
  fillRepoBranchExecutors(form,repoDrawerState.branchExecutorId);
  fillRepoBranchModels(form,naming?.model||'');
  syncRepoBranchNaming(form);
}
function repoBranchOption(id,name,icon){
  const option=new Option(name,id);
  if(icon)option.dataset.brand=icon.split('/').at(-1);
  return option;
}
// AI branch naming runs on the dispatching user's credentials, like role
// nodes, so the picker offers the same configured CLIs as the role editor
// (executorConfigured). A saved CLI that is not configured for this user stays
// visible but disabled, so editing other fields keeps the stored setting.
function fillRepoBranchExecutors(form,selected=''){
  const executors=(state.data.executors||[]).filter(executor=>executor.kind);
  const usable=executors.filter(executor=>executorConfigured(executor.id));
  const icon=executor=>window.AgentFlowAssistantModels.cliIcon(executor.kind);
  const options=[new Option(usable.length||selected?lfT('选择 CLI','Choose a CLI'):executorModelCatalogRequest?lfT('检查配置中…','Checking configuration…'):lfT('无可用 CLI，请先在个人配置中配置','No configured CLI. Configure one in Settings.'),'')];
  if(selected&&!usable.some(executor=>executor.id===selected)){
    const saved=executors.find(executor=>executor.id===selected);
    const status=executorModelCatalogRequest?lfT('检查配置中','checking'):lfT('未配置','not configured');
    const option=repoBranchOption(selected,`${saved?.name||selected}（${status}）`,saved?icon(saved):'');
    option.disabled=true;
    options.push(option);
  }
  options.push(...usable.map(executor=>repoBranchOption(executor.id,executor.name||executor.id,icon(executor))));
  form.elements.workBranchExecutorId.replaceChildren(...options);
  form.elements.workBranchExecutorId.value=selected;
}
function fillRepoBranchModels(form,model='',custom=false){
  const fields=form.elements,executor=fields.workBranchExecutorId.value,choice=fields.workBranchModelChoice;
  const catalog=window.AgentFlowAssistantModels;
  const items=(executorModelCatalogs()[executor]?.models||[]).filter(item=>catalog.concreteModelId(item.id));
  const listed=items.some(item=>item.id===model);
  choice.replaceChildren(
    new Option(lfT('选择模型','Choose a model'),''),
    ...items.map(item=>repoBranchOption(item.id,item.name||item.id,catalog.modelIcon(item))),
  );
  if(executor)choice.add(new Option(lfT('手动输入模型 ID…','Enter a model ID…'),AGENT_CUSTOM_MODEL));
  const manual=!!executor&&(custom||!!model&&!listed);
  choice.disabled=!executor;
  choice.value=manual?AGENT_CUSTOM_MODEL:listed?model:'';
  fields.workBranchCustomModel.value=manual?model:'';
  form.querySelector('[data-work-branch-custom-model]').hidden=!manual;
}
function repoBranchModel(form){
  const fields=form.elements,choice=fields.workBranchModelChoice.value;
  return choice===AGENT_CUSTOM_MODEL?fields.workBranchCustomModel.value.trim():choice;
}
function syncRepoBranchNaming(form){
  const isAI=form.elements.workBranchNamingMode.value==='ai';
  form.querySelector('[data-work-branch-prefix]').hidden=isAI;
  form.querySelector('[data-work-branch-prompt]').hidden=!isAI;
  form.querySelector('[data-work-branch-custom-prefix]').hidden=form.elements.workBranchPrefix.value!=='custom';
  if(isAI){
    const user=state.currentUser?.id;
    const loading=loadExecutorModelCatalogs();
    // Repaint while the catalog loads so the picker says "checking" instead
    // of reporting configured CLIs as missing until the request returns.
    fillRepoBranchExecutors(form,form.elements.workBranchExecutorId.value);
    loading.then(()=>{
      if(repoDrawerOpen()&&state.currentUser?.id===user&&form.elements.workBranchNamingMode.value==='ai'){
        const manual=form.elements.workBranchModelChoice.value===AGENT_CUSTOM_MODEL;
        const model=repoBranchModel(form);
        fillRepoBranchExecutors(form,form.elements.workBranchExecutorId.value);
        fillRepoBranchModels(form,model,manual&&!model);
      }
    });
  }
}
function repoBranchNamingPayload(form){
  const fields=form.elements;
  if(fields.workBranchNamingMode.value==='ai'){
    return {mode:'ai',executorId:fields.workBranchExecutorId.value,model:repoBranchModel(form),prompt:fields.workBranchPrompt.value.trim()};
  }
  const prefix=fields.workBranchPrefix.value;
  return {mode:'prefix',prefix:prefix==='custom'?fields.workBranchCustomPrefix.value.trim():prefix};
}
function openRepoDrawer(repoId=''){
  const projectId=state.projectAdminDetailId;
  const project=(state.data.projects||[]).find(p=>p.id===projectId);
  if(!project||projectId==='new')return toast('保存项目后可用','warn');
  const repo=repoId?(state.data.repositories||[]).find(r=>r.id===repoId&&r.projectId===projectId):null;
  if(repoId&&!repo)return toast('仓库不存在或已被删除','err');
  const f=$('#repoDrawerForm');if(!f)return;
  const hasDefault=!projectNeedsDefaultRepository(project);
  const repoAddress=globalThis.LoopForgeGitRepositoryReference(repo);
  const parsedName=parseGongfengRepoURL(repoAddress)?.name||'';
  Object.assign(repoDrawerState,{projectId,repoId:repo?.id||'',nameTouched:!!repo&&!!repo.name&&repo.name!==parsedName,saving:false,returnFocus:document.activeElement});
  f.elements.id.value=repo?.id||'';
  f.elements.repoUrl.value=repoAddress;
  f.elements.webUrl.value=repo?.provider==='ssh'?repo.webUrl||'':'';
  f.elements.name.value=repo?.name||'';
  f.elements.defaultBranch.value=repo?.defaultBranch||'main';
  f.elements.integrateBranch.value=repo?.integrateBranch||'';
  fillRepoBranchNaming(f,repo?.workBranchNaming);
  f.elements.localPath.value=repo?.localPath||'';
  $('#repoDrawerAdvanced').open=!!repo?.localPath;
  $('#repoDrawerNameField').hidden=!repoDrawerState.nameTouched;
  $('#repoDrawerTitle').textContent=repo?'编辑代码仓库':'添加代码仓库';
  $('#repoDrawerSave').disabled=false;
  setRepoDrawerSwitch(repo?project.defaultRepositoryId===repo.id:!hasDefault);
  gitSSHKeyCache=null;
  repoDrawerError(false);syncRepoDrawerDetect();
  if(repo?.capability)renderRepoIdentity(repo.capability);
  else if(repo?.identity)renderRepoIdentity(repo.identity);
  else renderRepoIdentity(null);
  if(repo?.id)loadRepoIdentity(repo.id);
  else if(repoAddress)scheduleRepoIdentityPreview();
  const drawer=$('#repoDrawer');
  drawer.inert=false;drawer.setAttribute('aria-hidden','false');
  drawer.classList.add('open');$('#repoDrawerScrim').classList.add('open');
  if(typeof mountGitHubRepoPicker==='function')mountGitHubRepoPicker(drawer.querySelector('[data-github-repositories]'),repository=>{
    f.elements.repoUrl.value=repository.html_url;
    f.elements.defaultBranch.value=repository.default_branch||'main';
    syncRepoDrawerDetect();scheduleRepoIdentityPreview();
  });
  setTimeout(()=>f.elements.repoUrl.focus(),120);
}
function closeRepoDrawer(opt){
  const drawer=$('#repoDrawer');if(!drawer||!drawer.classList.contains('open'))return;
  drawer.classList.remove('open');$('#repoDrawerScrim')?.classList.remove('open');
  drawer.setAttribute('aria-hidden','true');drawer.inert=true;
  repoIdentityPreviewSeq++;
  if(repoIdentityPreviewTimer){clearTimeout(repoIdentityPreviewTimer);repoIdentityPreviewTimer=null}
  const back=repoDrawerState.returnFocus;repoDrawerState.returnFocus=null;
  if(opt?.restoreFocus!==false&&back&&document.contains(back))back.focus?.();
}
function repoDrawerPayload(f,info){
  const existing=(state.data.repositories||[]).find(r=>r.id===repoDrawerState.repoId)||{};
  const payload={...existing,id:existing.id||undefined,projectId:repoDrawerState.projectId,provider:info.provider||'gongfeng',name:f.elements.name.value.trim()||info.name,gongfengProjectId:info.project,webUrl:info.webUrl,cloneUrl:info.cloneUrl,defaultBranch:f.elements.defaultBranch.value.trim()||'main',integrateBranch:f.elements.integrateBranch.value.trim(),localPath:f.elements.localPath.value.trim(),repoUrl:f.elements.repoUrl.value.trim()};
  payload.workBranchNaming=repoBranchNamingPayload(f);
  if(['ssh','http','https'].includes(info.provider)){payload.gongfengProjectId='';payload.webUrl=f.elements.webUrl.value.trim()}
  delete payload.gitToken;if(!payload.id)delete payload.id;
  return payload;
}
// A project with no valid default repository adopts the next repository saved into it.
function projectNeedsDefaultRepository(project){
  return !(state.data.repositories||[]).some(r=>r.projectId===project?.id&&r.id===project?.defaultRepositoryId);
}
async function saveProjectDefaultRepository(project,repoId){
  const next=await persistProject({...project,defaultRepositoryId:repoId});
  if(next)syncProjectDraftDefaultRepo(project.id,next.defaultRepositoryId||'');
  return next;
}
async function saveRepoDrawer(e){
  e.preventDefault();
  if(repoDrawerState.saving)return;
  const f=e.currentTarget,info=parseGongfengRepoURL(f.elements.repoUrl.value);
  if(!info){repoDrawerError(true);f.elements.repoUrl.focus();return}
  const projectId=repoDrawerState.projectId,project=(state.data.projects||[]).find(p=>p.id===projectId);
  if(!project)return toast('请先保存项目','warn');
  const makeDefault=$('#repoDrawerDefault').classList.contains('on'),payload=repoDrawerPayload(f,info),editing=!!payload.id;
  if(payload.workBranchNaming.mode==='prefix'&&f.elements.workBranchPrefix.value==='custom'&&!payload.workBranchNaming.prefix){
    f.elements.workBranchCustomPrefix.focus();
    return toast('请输入自定义前缀，或选择无前缀','warn');
  }
  if(payload.workBranchNaming.mode==='ai'&&(!payload.workBranchNaming.executorId||!payload.workBranchNaming.model)){
    return toast(lfT('请选择 AI 分支命名的 CLI 和模型','Choose the CLI and model for AI branch naming'),'warn');
  }
  const branchExecutor=payload.workBranchNaming.executorId;
  if(payload.workBranchNaming.mode==='ai'&&branchExecutor!==repoDrawerState.branchExecutorId&&!executorConfigured(branchExecutor)){
    f.elements.workBranchExecutorId.focus();
    return toast(executorModelCatalogRequest?lfT('正在检查执行器配置，请稍后再试','Checking executor configuration, try again shortly'):lfT('请选用已配置的 CLI','Choose a configured CLI'),'warn');
  }
  repoDrawerState.saving=true;$('#repoDrawerSave').disabled=true;
  try{
    captureProjectAdminForm();
    const repo=await api('/api/repositories',{method:editing?'PUT':'POST',body:JSON.stringify(payload)});
    const list=state.data.repositories||(state.data.repositories=[]),ri=list.findIndex(r=>r.id===repo.id);
    if(ri>=0)list[ri]=repo;else list.push(repo);
    const wasDefault=project.defaultRepositoryId===repo.id,nextDefault=makeDefault?repo.id:(wasDefault?'':project.defaultRepositoryId||'');
    let defaultError='';
    if(nextDefault!==(project.defaultRepositoryId||'')){
      try{await saveProjectDefaultRepository(project,nextDefault)}
      catch(err){defaultError=`仓库已保存，${makeDefault?'设为默认':'取消默认'}失败：${err.message}`}
    }
    closeRepoDrawer({restoreFocus:false});
    renderAll();
    refreshProjectAdminRepos(repo.id);
    toast(defaultError||(editing?'仓库已保存':`仓库已添加${makeDefault&&!wasDefault?'，并设为默认':''}`),defaultError?'err':'ok');
  }catch(err){toast(err.message,'err')}
  finally{repoDrawerState.saving=false;const btn=$('#repoDrawerSave');if(btn)btn.disabled=false}
}
function bindRepoDrawer(){
  const f=$('#repoDrawerForm');if(!f||f.dataset.bound)return;f.dataset.bound='true';
  f.onsubmit=saveRepoDrawer;
  f.elements.repoUrl.addEventListener('input',()=>{syncRepoDrawerDetect();scheduleRepoIdentityPreview()});
  f.elements.name.addEventListener('input',()=>{repoDrawerState.nameTouched=!!f.elements.name.value.trim();syncRepoDrawerDetect()});
  f.elements.workBranchNamingMode.addEventListener('change',()=>syncRepoBranchNaming(f));
  f.elements.workBranchPrefix.addEventListener('change',()=>syncRepoBranchNaming(f));
  f.elements.workBranchExecutorId.addEventListener('change',()=>fillRepoBranchModels(f));
  f.elements.workBranchModelChoice.addEventListener('change',()=>{
    const manual=f.elements.workBranchModelChoice.value===AGENT_CUSTOM_MODEL;
    f.querySelector('[data-work-branch-custom-model]').hidden=!manual;
    if(manual)f.elements.workBranchCustomModel.focus();
  });
  $('#repoDrawerRename').onclick=()=>{repoDrawerState.nameTouched=true;$('#repoDrawerNameField').hidden=false;f.elements.name.focus();f.elements.name.select()};
  $('#repoDrawerIdentity')?.addEventListener('click',e=>{
    if(e.target.closest('[data-repo-identity-credentials]')){closeRepoDrawer();gotoCredential('gitHttpCredentials');return}
    if(e.target.closest('[data-repo-identity-yunxiao]'))toast('云效绑定入口将在连接器配置中提供；当前不会自动同步','warn');
  });
  $('#repoDrawerDefault').onclick=()=>setRepoDrawerSwitch(!$('#repoDrawerDefault').classList.contains('on'));
  $$('[data-repo-drawer-close]').forEach(b=>b.onclick=closeRepoDrawer);
  $('#repoDrawerScrim').onclick=closeRepoDrawer;
  document.addEventListener('keydown',e=>{
    if(e.key!=='Escape'||!repoDrawerOpen()||$('#gitSSHKeyDialog')?.open||$('#confirmModal')?.classList.contains('open'))return;
    e.preventDefault();e.stopImmediatePropagation();closeRepoDrawer();
  },true);
}
