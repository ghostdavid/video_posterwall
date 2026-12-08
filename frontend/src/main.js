import './style.css';
import * as api from '../wailsjs/go/main/App';

const $ = id => document.getElementById(id);
const app = {
  snapshot: null,
  album: null,
  settings: {backend: 'auto', season_count: 1, show_name: '', show_name_set: false, poster_source: '', poster_remove: false, season_posters: {}, season_poster_remove: []},
  selected: null,
  checked: new Set(),
  gpuAvailable: false,
  gpuWorking: false,
  showNameDirty: false,
  albumCompletion: -1,
  loadedRoot: '',
  lastCompletion: 0,
  localStatus: '',
};
const imageCache = new Map();
let polling = false;
let previewTimer = null;
let modalQueue = Promise.resolve();
let gpuRenderer = null;

function escapeHTML(value) {
  return String(value ?? '').replace(/[&<>"']/g, char => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[char]));
}
function baseName(path) { return String(path || '').split(/[\\/]/).pop() || ''; }
function dirName(path) { return String(path || '').replace(/[\\/][^\\/]*$/, ''); }
function joinPath(root, name) { return root + (root.includes('\\') ? '\\' : '/') + name; }
function shortTarget(path) { return path ? `${baseName(dirName(path))}/${baseName(path)}` : '—'; }
function isBusy() { return Boolean(app.snapshot?.job?.busy || app.gpuWorking); }
function selectedEpisode() { return app.selected?.type === 'episode' ? app.album?.episodes?.find(item => item.key === app.selected.key) : null; }
function formatSize(size) {
  if (size < 0) return '—';
  let value = Number(size || 0);
  for (const unit of ['B', 'KB', 'MB', 'GB', 'TB']) {
    if (value < 1024 || unit === 'TB') return unit === 'B' ? `${value.toFixed(0)} B` : `${value.toFixed(1)} ${unit}`;
    value /= 1024;
  }
  return `${size} B`;
}
function formatDuration(seconds) {
  if (!seconds || seconds <= 0) return '—';
  const total = Math.round(seconds), hours = Math.floor(total / 3600), remainder = total % 3600;
  return hours ? `${hours}:${String(Math.floor(remainder / 60)).padStart(2, '0')}:${String(remainder % 60).padStart(2, '0')}` : `${Math.floor(remainder / 60)}:${String(remainder % 60).padStart(2, '0')}`;
}
function fileSummary(info) {
  if (!info) return '—';
  const ext = (info.ext || '').replace(/^\./, '').toUpperCase() || '文件';
  const parts = [ext, formatSize(info.size)];
  if (info.width && info.height) parts.push(`${info.width}×${info.height}`);
  if (info.duration) parts.push(formatDuration(info.duration));
  if (info.codec) parts.push(info.codec);
  if (info.format && info.format.toUpperCase() !== ext) parts.push(info.format);
  return parts.join(' · ') + (info.note ? `（${info.note}）` : '');
}
function setStatus(message) { app.localStatus = message || ''; $('status').textContent = message || app.snapshot?.job?.message || '就绪'; $('status').title = $('status').textContent; }

function showDialog(title, text, confirmation = false) {
  const task = modalQueue.then(() => new Promise(resolve => {
    const dialog = $('message-dialog');
    $('dialog-title').textContent = title;
    $('dialog-text').textContent = text;
    $('dialog-cancel').hidden = !confirmation;
    $('dialog-ok').textContent = confirmation ? '确定' : '关闭';
    $('dialog-ok').value = confirmation ? 'yes' : 'ok';
    const author = app.snapshot?.author || '';
    $('dialog-author').hidden = !author;
    $('dialog-author').textContent = author;
    dialog.returnValue = '';
    dialog.addEventListener('close', () => resolve(!confirmation || dialog.returnValue === 'yes'), {once: true});
    dialog.showModal();
    (confirmation ? $('dialog-cancel') : $('dialog-ok')).focus();
  }));
  modalQueue = task.then(() => undefined, () => undefined);
  return task;
}
function errorText(error) { return String(error?.message || error || '未知错误').replace(/^Error:\s*/, ''); }

function detectGPU() {
  try {
    app.gpuAvailable = Boolean(document.createElement('canvas').getContext('webgl2'));
  } catch {
    app.gpuAvailable = false;
  }
}
function readSettings(forceShowName = false) {
  return {
    backend: app.gpuAvailable ? 'webgl' : 'cpu',
    season_count: Math.max(1, Math.min(99, Number($('season-count').value) || 1)),
    show_name: $('show-name').value.trim(),
    show_name_set: forceShowName || app.showNameDirty,
    poster_source: app.settings.poster_source || '',
    poster_remove: Boolean(app.settings.poster_remove),
    season_posters: {...(app.settings.season_posters || {})},
    season_poster_remove: [...(app.settings.season_poster_remove || [])],
  };
}

async function getImage(path) {
  if (imageCache.has(path)) return imageCache.get(path);
  const request = api.ImageData(path);
  imageCache.set(path, request);
  while (imageCache.size > 4) imageCache.delete(imageCache.keys().next().value);
  try { return await request; } catch (error) { imageCache.delete(path); throw error; }
}
async function setPosterImage(id, path, emptyText) {
  const holder = $(id), image = holder.querySelector('img'), label = holder.querySelector('span');
  holder.dataset.path = path || '';
  holder.classList.remove('has-image');
  label.textContent = path ? '正在读取封面…' : emptyText;
  if (!path) return false;
  try {
    const source = await getImage(path);
    if (holder.dataset.path !== path) return false;
    image.src = source;
    await image.decode();
    if (holder.dataset.path !== path) return false;
    holder.classList.add('has-image');
    return true;
  } catch (error) {
    if (holder.dataset.path === path) {
      holder.classList.remove('has-image');
      image.removeAttribute('src');
      label.textContent = holder.classList.contains('small') ? '无' : '图片无法预览（格式不受支持或文件损坏）';
    }
    return false;
  }
}

function seasonDirectory(number) {
  const action = app.album?.plan?.find(item => item.kind === 'mkdir' && item.desc.startsWith(`创建第 ${number} 季目录`));
  return action?.dst || joinPath(app.album?.root || '', `Season ${number}`);
}
function seasonPosterText(number, source = '') {
  if ((app.settings.season_poster_remove || []).includes(number)) return '已清除（生成时删除季封面）';
  if (app.settings.season_posters?.[number]) return `自定义：${baseName(app.settings.season_posters[number])}`;
  const first = app.album?.episodes?.find(item => item.season === number && item.cover)?.cover?.path;
  if (source) {
    if (source === first) return `默认：本季首个条目的封面（${baseName(source)}）`;
    return `沿用/迁移已有 ${baseName(source)}`;
  }
  if (first) return `默认：本季首个条目的封面（${baseName(first)}）`;
  return '本季暂无可用封面';
}

function renderTable() {
  const scroll = $('table-scroll'), left = scroll.scrollLeft, top = scroll.scrollTop;
  const tbody = $('episode-rows');
  if (!app.album) {
    tbody.innerHTML = '<tr class="empty"><td colspan="11">请选择视频专辑文件夹，或直接输入路径后重新载入</td></tr>';
    return;
  }
  if (!app.album.episodes?.length) {
    tbody.innerHTML = '<tr class="empty"><td colspan="11">文件夹及其子目录中没有识别到视频文件</td></tr>';
    return;
  }
  const rows = [];
  for (let season = 1; season <= app.album.season_count; season++) {
    const episodes = app.album.episodes.filter(item => item.season === season);
    const selected = app.selected?.type === 'season' && app.selected.number === season ? ' selected' : '';
    const cover = app.settings.season_posters?.[season] || episodes.find(item => item.cover)?.cover?.path || '';
    const seasonValues = ['', '', '', `第 ${season} 季`, `共 ${episodes.length} 集`, '季标题行', cover ? baseName(cover) : '—', seasonPosterText(season), `${baseName(seasonDirectory(season))}/season.nfo`, `${baseName(seasonDirectory(season))}/`, '季级元数据'];
    rows.push(`<tr class="season${selected}" data-type="season" data-season="${season}">${seasonValues.map(value => `<td title="${escapeHTML(value)}">${escapeHTML(value)}</td>`).join('')}</tr>`);
    for (const episode of episodes) {
      const checked = app.checked.has(episode.key) ? ' checked' : '';
      const selectedRow = app.selected?.type === 'episode' && app.selected.key === episode.key ? ' selected' : '';
      const conflict = episode.status?.startsWith('条目已整组跳过') ? ' conflict' : '';
      const fields = episode.nfo_fields || {};
      const existing = episode.has_nfo ? `${baseName(episode.existing_nfo_path) || 'NFO'}：${['title', 'season', 'episode', 'thumb'].filter(key => fields[key]).map(key => `${key}=${fields[key]}`).join(' / ')}` : '无';
      const options = Array.from({length: app.album.season_count}, (_, index) => `<option value="${index + 1}"${index + 1 === episode.season ? ' selected' : ''}>${index + 1}</option>`).join('');
      const values = [
        `<input type="checkbox" data-check="${escapeHTML(episode.key)}" aria-label="选择 ${escapeHTML(episode.title)}"${checked}>`,
        `<select data-season-key="${escapeHTML(episode.key)}" aria-label="调整 ${escapeHTML(episode.title)} 的季">${options}</select>`,
        escapeHTML(episode.episode_no), `　　└ ${escapeHTML(episode.title)}`, escapeHTML(episode.video?.path ? baseName(episode.video.path) : '—'),
        escapeHTML(fileSummary(episode.video)), escapeHTML(episode.cover ? baseName(episode.cover.path) : '—'), escapeHTML(fileSummary(episode.cover)),
        escapeHTML(existing), escapeHTML(shortTarget(episode.nfo_path)),
        escapeHTML(`${episode.status || '待处理'}｜${episode.issues?.length ? episode.issues.join('；') : '正常'}${episode.fingerprint ? `｜指纹 ${episode.fingerprint.slice(0, 8)}` : ''}`),
      ];
      rows.push(`<tr class="episode${selectedRow}${conflict}" data-type="episode" data-key="${escapeHTML(episode.key)}">${values.map(value => `<td title="${escapeHTML(String(value).replace(/<[^>]*>/g, ''))}">${value}</td>`).join('')}</tr>`);
    }
  }
  tbody.innerHTML = rows.join('');
  scroll.scrollLeft = left;
  scroll.scrollTop = top;
  updateButtons();
}

function detailRows(rows) {
  $('detail-table').querySelector('tbody').innerHTML = rows.map(([field, value]) => `<tr><td title="${escapeHTML(field)}">${escapeHTML(field)}</td><td title="${escapeHTML(value)}">${escapeHTML(value)}</td></tr>`).join('');
}
async function renderDetail() {
  const seasonSettings = $('season-cover-settings');
  if (!app.album || !app.selected) {
    $('detail-caption').textContent = '选中一行查看详情';
    seasonSettings.hidden = true;
    detailRows([]);
    await setPosterImage('detail-cover', '', '选中季标题行预览季封面，选中子视频行预览该条目封面');
    return;
  }
  if (app.selected.type === 'season') {
    const number = app.selected.number;
    const episodes = app.album.episodes.filter(item => item.season === number);
    const directory = seasonDirectory(number);
    const nfo = joinPath(directory, 'season.nfo');
    $('detail-caption').textContent = `第 ${number} 季 · 季级元数据`;
    seasonSettings.hidden = false;
    $('season-cover-title').textContent = `第 ${number} 季封面设置`;
    const combo = $('season-cover-combo');
    const choices = episodes.filter(item => item.cover);
    combo.innerHTML = choices.length ? choices.map(item => `<option value="${escapeHTML(item.cover.path)}">第 ${item.episode_no} 集 · ${escapeHTML(item.title)}（${escapeHTML(baseName(item.cover.path))}）</option>`).join('') : '<option value="">本季没有可用的条目封面</option>';
    const source = await api.EffectiveSeasonPoster(number);
    if (app.selected?.type !== 'season' || app.selected.number !== number) return;
    $('season-poster-info').textContent = seasonPosterText(number, source);
    await setPosterImage('detail-cover', source, '该季暂无封面；可在本页下方设置');
    detailRows([
      ['类型', '季'], ['季标题 / title', `第 ${number} 季`], ['季名称 / seasonname', '不再写入'], ['季编号 / seasonnumber', String(number)],
      ['排序 / sorttitle', `季 ${String(number).padStart(2, '0')}`], ['所属剧集 / showtitle', app.album.show_name], ['剧集关联 ID', app.album.series_id || '待生成'],
      ['本季条目数', `${episodes.length} 个`], ['季目录', directory], ['season.nfo', nfo], ['季封面', source || '无'],
      ['季封面来源', seasonPosterText(number, source)], ['season.nfo 封面引用', '不写入；由本地图片自动发现'],
    ]);
    return;
  }
  const episode = selectedEpisode();
  if (!episode) return;
  seasonSettings.hidden = true;
  const fields = episode.nfo_fields || {};
  $('detail-caption').textContent = `第 ${episode.season} 季 · 第 ${episode.episode_no} 集 · ${episode.title}`;
  await setPosterImage('detail-cover', episode.cover?.path || '', '该条目没有同名封面图');
  detailRows([
    ['类型', '单集'], ['单集标题 / title', episode.title], ['所属剧集 / showtitle', app.album.show_name], ['剧集关联 ID', app.album.series_id || '待生成'],
    ['单集 ID', episode.persistent_id || fields.id || '待生成'], ['季 / season', String(episode.season)], ['集 / episode', String(episode.episode_no)],
    ['时长 / runtime', episode.video?.duration ? `${Math.max(1, Math.round(episode.video.duration / 60))} 分钟` : '—'],
    ['封面（本地同名图）', episode.cover ? baseName(episode.cover.path) : '无'], ['原始视频名', episode.original_video_name || '—'],
    ['视频文件', episode.video ? baseName(episode.video.path) : '—'], ['视频信息', fileSummary(episode.video)], ['封面信息', fileSummary(episode.cover)],
    ['目标季目录', episode.season_dir || '—'], ['NFO 文件', episode.nfo_path || '—'], ['磁盘上已有 NFO', episode.existing_nfo_path || '无'],
    ['已有 NFO 标题', fields.title || '—'], ['已有 NFO 季 / 集', `${fields.season || '—'} / ${fields.episode || '—'}`], ['已有 NFO 封面', fields.thumb || '—'],
    ['状态', `${episode.status}；${episode.issues?.length ? episode.issues.join('；') : '正常'}`],
  ]);
}
async function updatePosterView() {
  const source = app.settings.poster_source || '';
  if (source) {
    $('album-poster-info').textContent = `已选：${baseName(source)}（生成时转换为 poster.jpg）`;
    await setPosterImage('album-poster', source, '无');
  } else if (app.settings.poster_remove) {
    $('album-poster-info').textContent = '已清除：生成时删除已有 poster.jpg';
    await setPosterImage('album-poster', '', '无');
  } else if (app.album) {
    $('album-poster-info').textContent = '沿用已有 poster.jpg（若存在，未设置更改）';
    const found = await setPosterImage('album-poster', joinPath(app.album.root, 'poster.jpg'), '无');
    if (!found && !app.settings.poster_source && !app.settings.poster_remove) $('album-poster-info').textContent = '未设置专辑封面（不生成 poster.jpg）';
  } else {
    $('album-poster-info').textContent = '未设置专辑封面（不生成 poster.jpg）';
    await setPosterImage('album-poster', '', '无');
  }
  $('album-poster-info').title = $('album-poster-info').textContent;
}
function renderAll() {
  renderTable();
  renderDetail().catch(error => setStatus(errorText(error)));
  updatePosterView().catch(() => undefined);
  updateButtons();
}
function updateLogs() {
  const logs = app.snapshot?.logs || [];
  const text = logs.join('\n');
  if ($('logs').textContent !== text) {
    const atBottom = $('logs').scrollHeight - $('logs').scrollTop - $('logs').clientHeight < 30;
    $('logs').textContent = text;
    if (atBottom) $('logs').scrollTop = $('logs').scrollHeight;
  }
}
function updateButtons() {
  const busy = isBusy(), hasAlbum = Boolean(app.album), ready = !busy;
  for (const id of ['pick', 'reload', 'poster-custom', 'poster-clear']) $(id).disabled = busy;
  $('folder').disabled = busy;
  $('show-name').disabled = busy;
  $('season-count').disabled = busy;
  $('generate').disabled = busy || !hasAlbum;
  $('clear-prefixes').disabled = busy || !hasAlbum || !app.album.episodes.some(item => item.applied_prefix);
  $('undo').disabled = busy || !app.snapshot?.can_undo;
  $('stop').disabled = !app.snapshot?.job?.busy;
  for (const id of ['select-all', 'select-none', 'move-up', 'move-down', 'refresh-view', 'delete-nfo', 'poster-from-row']) $(id).disabled = busy || !hasAlbum;
  for (const id of ['season-from-combo', 'season-custom', 'season-clear', 'season-cover-combo']) $(id).disabled = busy || app.selected?.type !== 'season';
  document.querySelectorAll('#episode-rows input, #episode-rows select').forEach(control => { control.disabled = busy; });
}
function applySnapshot(snapshot, forceAlbum = false) {
  app.snapshot = snapshot;
  $('local-author').hidden = !snapshot.author;
  $('local-author').textContent = snapshot.author || '';
  $('progress').max = Math.max(1, snapshot.job.total || 1);
  $('progress').value = Math.min($('progress').max, snapshot.job.done || 0);
  if (snapshot.job.busy) app.localStatus = '';
  $('status').textContent = app.localStatus || snapshot.job.message || '就绪';
  $('status').title = $('status').textContent;
  if (snapshot.album && (forceAlbum || !app.album || app.albumCompletion !== snapshot.job.completion)) {
    app.album = snapshot.album;
    app.loadedRoot = snapshot.album.root;
    app.settings = snapshot.settings;
    app.albumCompletion = snapshot.job.completion;
    app.showNameDirty = false;
    $('folder').value = snapshot.album.root;
    $('show-name').value = snapshot.album.show_name;
    $('season-count').value = snapshot.album.season_count;
    if (app.selected?.type === 'episode' && !app.album.episodes.some(item => item.key === app.selected.key)) app.selected = null;
    if (app.selected?.type === 'season' && app.selected.number > app.album.season_count) app.selected = null;
    renderAll();
  }
  updateLogs();
  updateButtons();
}

async function loadAlbum(reset = false, explicitRoot = '') {
  if (isBusy()) return;
  const root = (explicitRoot || $('folder').value).trim();
  if (!root) { await showDialog('提示', '请先选择视频专辑文件夹，或输入专辑路径。'); return; }
  const normalize = value => value.replace(/[\\/]+$/, '').replace(/[\\/]/g, '\\').toLowerCase();
  if (!reset && app.loadedRoot && normalize(root) !== normalize(app.loadedRoot)) reset = true;
  if (reset) {
    app.selected = null;
    app.checked.clear();
    app.showNameDirty = false;
    app.settings.poster_source = '';
    app.settings.poster_remove = false;
    app.settings.season_posters = {};
    app.settings.season_poster_remove = [];
  }
  const settings = readSettings(false);
  app.album = null;
  app.albumCompletion = -1;
  app.localStatus = '';
  renderAll();
  try {
    await api.Load(root, settings, reset);
    await poll();
  } catch (error) {
    setStatus(errorText(error));
    await showDialog('无法扫描', errorText(error));
  }
}
async function preview(showError = false) {
  if (!app.album || isBusy()) return false;
  const settings = readSettings(true);
  try {
    await api.Preview(settings);
    const snapshot = await api.Snapshot();
    applySnapshot(snapshot, true);
    setStatus(`计划已更新：${(snapshot.album.plan || []).filter(item => item.enabled).length} 条动作`);
    return true;
  } catch (error) {
    setStatus(`生成设置无效：${errorText(error)}`);
    try { applySnapshot(await api.Snapshot(), true); } catch (_) {}
    if (showError) await showDialog('无法生成', errorText(error));
    return false;
  }
}

function initGPURenderer() {
  if (gpuRenderer) return gpuRenderer;
  const canvas = document.createElement('canvas');
  canvas.width = 9; canvas.height = 8;
  const gl = canvas.getContext('webgl2', {preserveDrawingBuffer: true});
  if (!gl) throw new Error('WebGL2 不可用');
  const compile = (type, source) => {
    const shader = gl.createShader(type); gl.shaderSource(shader, source); gl.compileShader(shader);
    if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(shader) || 'WebGL 着色器编译失败');
    return shader;
  };
  const program = gl.createProgram();
  gl.attachShader(program, compile(gl.VERTEX_SHADER, '#version 300 es\nin vec2 p;out vec2 uv;void main(){uv=p*.5+.5;gl_Position=vec4(p,0.,1.);}'));
  gl.attachShader(program, compile(gl.FRAGMENT_SHADER, '#version 300 es\nprecision highp float;in vec2 uv;uniform sampler2D image;out vec4 color;void main(){color=texture(image,uv);}'));
  gl.linkProgram(program);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program) || 'WebGL 程序链接失败');
  gl.useProgram(program);
  const buffer = gl.createBuffer(); gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
  const position = gl.getAttribLocation(program, 'p'); gl.enableVertexAttribArray(position); gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 0, 0);
  const output = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, output);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 9, 8, 0, gl.RGBA, gl.UNSIGNED_BYTE, null);
  const framebuffer = gl.createFramebuffer(); gl.bindFramebuffer(gl.FRAMEBUFFER, framebuffer);
  gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, output, 0);
  if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error('WebGL 指纹帧缓冲区不可用');
  gpuRenderer = {gl, program, output, framebuffer};
  return gpuRenderer;
}
function loadHTMLImage(source) {
  return new Promise((resolve, reject) => {
    const image = new Image();
    image.onload = () => resolve(image);
    image.onerror = () => reject(new Error('图片无法由 WebView2 解码'));
    image.src = source;
  });
}
async function gpuFingerprint(path) {
  const source = await api.ImageData(path), image = await loadHTMLImage(source);
  const {gl, program, framebuffer} = initGPURenderer();
  gl.useProgram(program);
  const texture = gl.createTexture(); gl.bindTexture(gl.TEXTURE_2D, texture);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE); gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, true);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, image);
  gl.bindFramebuffer(gl.FRAMEBUFFER, framebuffer); gl.viewport(0, 0, 9, 8); gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
  const pixels = new Uint8Array(9 * 8 * 4); gl.readPixels(0, 0, 9, 8, gl.RGBA, gl.UNSIGNED_BYTE, pixels);
  if (gl.getError() !== gl.NO_ERROR) { gl.deleteTexture(texture); image.src = ''; throw new Error('WebGL 像素读取失败'); }
  gl.deleteTexture(texture); image.src = '';
  let hash = 0n;
  for (let y = 0; y < 8; y++) for (let x = 0; x < 8; x++) {
    const gray = offset => .299 * pixels[offset] + .587 * pixels[offset + 1] + .114 * pixels[offset + 2];
    const left = gray((y * 9 + x) * 4), right = gray((y * 9 + x + 1) * 4);
    hash = (hash << 1n) | (right > left ? 1n : 0n);
  }
  return hash.toString(16).padStart(16, '0');
}
async function finishGPUScan() {
  if (!app.album || app.settings.backend !== 'webgl') return;
  app.gpuWorking = true; updateButtons();
  const hashes = {}, failures = {};
  try {
    const episodes = app.album.episodes.filter(item => item.cover);
    let done = 0;
    for (const episode of episodes) {
      setStatus(`GPU 封面指纹 ${++done}/${episodes.length}`);
      try { hashes[episode.key] = await gpuFingerprint(episode.cover.path); }
      catch (error) { failures[episode.key] = errorText(error); }
    }
    const failed = Object.keys(failures).length;
    if (failed) await api.Log(`WebGL 有 ${failed} 张封面处理失败，本批回退 CPU 计算指纹。`);
    await api.ApplyFingerprints(hashes, failures, !failed);
    app.localStatus = '';
    applySnapshot(await api.Snapshot(), true);
  } catch (error) {
    await showDialog('封面指纹处理失败', errorText(error));
  } finally {
    app.gpuWorking = false;
    updateButtons();
  }
}

async function handleCompletion(snapshot) {
  const job = snapshot.job;
  if (job.error) { await showDialog(`${job.kind}失败`, job.error); return; }
  if (job.kind === '扫描') {
    setStatus(snapshot.album ? `扫描完成：${snapshot.album.episodes.length} 个条目 / ${snapshot.album.season_count} 季` : job.message);
    await finishGPUScan();
    return;
  }
  const summary = job.summary;
  if (!summary) return;
  const root = summary.root || snapshot.album?.root || $('folder').value;
  const detail = summary.failed || summary.cancelled || summary.skipped ? '部分动作未执行、跳过或失败，请查看运行日志；不能把本次操作视为完整完成。' : '所有计划动作已完成。';
  const message = `成功 ${summary.ok} 条，失败 ${summary.failed} 条，跳过 ${summary.skipped} 条${summary.cancelled ? '（已中止）' : ''}`;
  if (['生成', '恢复原始文件名', '撤销'].includes(job.kind)) {
    await showDialog(`${job.kind}结果`, `${message}\n\n${detail}\n\n将自动重新扫描专辑。`);
    await loadAlbum(false, root);
  } else if (job.kind === '删除 NFO') {
    await loadAlbum(false, root);
  }
}
async function poll() {
  if (polling) return;
  polling = true;
  try {
    const snapshot = await api.Snapshot();
    const completionChanged = snapshot.job.completion !== app.lastCompletion;
    if (completionChanged) app.lastCompletion = snapshot.job.completion;
    applySnapshot(snapshot);
    if (completionChanged && !snapshot.job.busy && snapshot.job.completion > 0) await handleCompletion(snapshot);
  } catch (error) {
    if (!app.snapshot) setStatus(`Wails 后端尚未连接：${errorText(error)}`);
  } finally { polling = false; }
}
async function refresh() {
  if (isBusy()) return;
  const snapshot = await api.Snapshot();
  applySnapshot(snapshot, true);
}

async function generate() {
  if (!app.album || isBusy() || !await preview(true)) return;
  const settings = readSettings(true), album = app.album;
  const plan = (album.plan || []).filter(item => item.enabled);
  const count = kind => plan.filter(item => item.kind === kind).length;
  const rootChange = plan.some(item => item.kind === 'rename_root');
  const summary = [
    `剧集名：${album.show_name}，关联 ID：${album.series_id}，季数：${album.season_count}，条目：${album.episodes.length}`, '',
    `规范剧集根目录 ${count('rename_root')} 个`, `创建季目录 ${count('mkdir')} 个`, `写入/更新 NFO ${count('write')} 个（含各季 season.nfo 与单集 NFO）`,
    `写入专辑/季封面 ${count('write_bytes')} 个`, `移动/重命名视频与封面 ${count('move')} 个（保留原始文件名字段，不改内容、不覆盖）`,
    `删除/清理文件 ${count('delete')} 个`, '', `目标剧集目录：${album.planned_root || album.root}`, '原内容保存在内存中，可用「撤销本次操作」恢复。',
  ].join('\n');
  if (!await showDialog('确认生成', summary, true)) { await api.Log('用户取消写盘'); return; }
  if (count('move') || rootChange) {
    const warning = `本次将把 ${count('move')} 个视频/封面文件移动到 Season N 目录，并添加“${album.show_name}”及当前 SxxEyy 前缀，原始文件名字段保持不变。\n${rootChange ? `剧集根目录将改为：${album.planned_root}\n` : ''}文件内容不会被修改，也不会覆盖已有文件，但目录结构和文件名会变化。\n\n确定继续执行吗？`;
    if (!await showDialog('二次确认：即将规范目录和媒体文件名', warning, true)) { await api.Log('用户在二次确认中取消'); return; }
  }
  try { await api.Generate(settings); await poll(); }
  catch (error) { await showDialog('无法生成', errorText(error)); }
}
async function clearPrefixes() {
  if (!app.album || isBusy()) return;
  if (!await showDialog('确认恢复原始文件名', '将在原目录中重命名视频、配对封面和单集 NFO，移除本工具管理的剧名和季集前缀。\n\n不会修改视频/图片内容，不会覆盖已有文件，也不会改变季目录或 NFO 内容。操作后自动刷新，可用「撤销本次操作」恢复。\n\n是否继续？', true)) return;
  try { await api.ClearPrefixes(); await poll(); }
  catch (error) { await showDialog('无法恢复原始文件名', errorText(error)); }
}
async function deleteSelectedNFOs() {
  if (!app.album || isBusy()) return;
  const selected = app.album.episodes.filter(item => app.checked.has(item.key));
  if (!selected.length) { await showDialog('提示', '请先在表格第一列勾选要处理的子视频。'); return; }
  const paths = [...new Set(selected.flatMap(item => [item.existing_nfo_path, item.nfo_path]).filter(Boolean))];
  if (!paths.length) { await showDialog('提示', '所选条目当前没有可删除的 NFO 文件。'); return; }
  const names = paths.slice(0, 8).map(baseName).join('、') + (paths.length > 8 ? ` 等共 ${paths.length} 个` : '');
  if (!await showDialog('确认删除 NFO', `将删除以下单集 NFO 文件：\n${names}\n\n视频和图片原文件不受影响。删除后可用「撤销本次操作」恢复。\n\n是否继续？`, true)) return;
  try { await api.DeleteNFOs(paths); await poll(); }
  catch (error) { await showDialog('删除 NFO 失败', errorText(error)); }
}

$('pick').addEventListener('click', async () => {
  try {
    const root = await api.SelectDirectory($('folder').value.trim());
    if (root) { $('folder').value = root; await loadAlbum(true, root); }
  } catch (error) { await showDialog('选择文件夹失败', errorText(error)); }
});
$('reload').addEventListener('click', () => loadAlbum(false));
$('folder').addEventListener('keydown', event => { if (event.key === 'Enter') loadAlbum(false); });
$('show-name').addEventListener('input', () => { app.showNameDirty = true; clearTimeout(previewTimer); previewTimer = setTimeout(() => preview(false), 350); });
$('season-count').addEventListener('change', () => preview(false));
$('generate').addEventListener('click', generate);
$('clear-prefixes').addEventListener('click', clearPrefixes);
$('undo').addEventListener('click', async () => {
  if (!await showDialog('确认撤销', '将恢复本次移动或改名的视频与封面，恢复被覆盖/删除的 NFO 与封面，删除本次新建的文件与空的季目录，最后恢复根目录名。\n\n是否继续？', true)) return;
  try { await api.Undo(); await poll(); } catch (error) { await showDialog('撤销失败', errorText(error)); }
});
$('stop').addEventListener('click', () => api.Cancel());
$('delete-nfo').addEventListener('click', deleteSelectedNFOs);
$('select-all').addEventListener('click', () => { app.album?.episodes.forEach(item => app.checked.add(item.key)); document.querySelectorAll('[data-check]').forEach(input => { input.checked = true; }); });
$('select-none').addEventListener('click', () => { app.checked.clear(); document.querySelectorAll('[data-check]').forEach(input => { input.checked = false; }); });
$('refresh-view').addEventListener('click', () => { renderAll(); setStatus(`列表已刷新：${app.album?.episodes.length || 0} 个条目 / ${app.album?.season_count || 0} 季（未扫描磁盘）`); });
for (const [id, delta] of [['move-up', -1], ['move-down', 1]]) $(id).addEventListener('click', async () => {
  const episode = selectedEpisode();
  if (!episode) { setStatus('请选中某个子视频行再调整顺序'); return; }
  try { await api.MoveEpisode(episode.key, delta); await refresh(); }
  catch (error) { setStatus(errorText(error)); }
});
$('episode-rows').addEventListener('click', event => {
  const row = event.target.closest('tr[data-type]');
  if (!row) return;
  app.selected = row.dataset.type === 'season' ? {type: 'season', number: Number(row.dataset.season)} : {type: 'episode', key: row.dataset.key};
  document.querySelectorAll('#episode-rows tr').forEach(item => item.classList.toggle('selected', item === row));
  renderDetail().catch(error => setStatus(errorText(error)));
  updateButtons();
});
$('episode-rows').addEventListener('change', event => {
  if (event.target.dataset.check) {
    if (event.target.checked) app.checked.add(event.target.dataset.check); else app.checked.delete(event.target.dataset.check);
  }
  if (event.target.dataset.seasonKey) {
    const key = event.target.dataset.seasonKey;
    api.ChangeSeason(key, Number(event.target.value)).then(refresh).catch(async error => { setStatus(errorText(error)); await refresh(); });
  }
});
$('poster-from-row').addEventListener('click', async () => {
  const episode = selectedEpisode();
  if (!episode?.cover) { await showDialog('提示', '请先在表格中选中一个带同名封面的子视频行。'); return; }
  app.settings.poster_source = episode.cover.path; app.settings.poster_remove = false;
  await preview(false); renderAll();
});
$('poster-custom').addEventListener('click', async () => {
  try {
    const path = await api.SelectImage($('folder').value.trim());
    if (path) { app.settings.poster_source = path; app.settings.poster_remove = false; if (app.album) await preview(false); renderAll(); }
  } catch (error) { await showDialog('选择图片失败', errorText(error)); }
});
$('poster-clear').addEventListener('click', async () => { app.settings.poster_source = ''; app.settings.poster_remove = true; if (app.album) await preview(false); renderAll(); });
$('season-from-combo').addEventListener('click', async () => {
  const number = app.selected?.number, path = $('season-cover-combo').value;
  if (!number || !path) { await showDialog('提示', '该季没有可选的条目封面，请用「自定义选图…」。'); return; }
  app.settings.season_posters[number] = path;
  app.settings.season_poster_remove = app.settings.season_poster_remove.filter(item => item !== number);
  await preview(false); renderAll();
});
$('season-custom').addEventListener('click', async () => {
  const number = app.selected?.number;
  if (!number) return;
  try {
    const path = await api.SelectImage($('folder').value.trim());
    if (path) {
      app.settings.season_posters[number] = path;
      app.settings.season_poster_remove = app.settings.season_poster_remove.filter(item => item !== number);
      await preview(false); renderAll();
    }
  } catch (error) { await showDialog('选择图片失败', errorText(error)); }
});
$('season-clear').addEventListener('click', async () => {
  const number = app.selected?.number;
  if (!number) return;
  delete app.settings.season_posters[number];
  if (!app.settings.season_poster_remove.includes(number)) app.settings.season_poster_remove.push(number);
  await preview(false); renderAll();
});
for (const [tab, page, otherTab, otherPage] of [['detail-tab', 'detail-page', 'log-tab', 'log-page'], ['log-tab', 'log-page', 'detail-tab', 'detail-page']]) {
  $(tab).addEventListener('click', () => { $(tab).classList.add('active'); $(otherTab).classList.remove('active'); $(page).hidden = false; $(otherPage).hidden = true; if (page === 'log-page') $('logs').scrollTop = $('logs').scrollHeight; });
}

const handle = $('split-handle'), split = $('split-view');
handle.addEventListener('pointerdown', event => {
  handle.setPointerCapture(event.pointerId); handle.classList.add('dragging');
  const move = eventMove => {
    const rect = split.getBoundingClientRect();
    if (window.innerWidth >= 1180) {
      const percent = Math.max(25, Math.min(75, (eventMove.clientX - rect.left) / rect.width * 100));
      split.style.setProperty('--split', `${percent}%`);
    } else {
      const percent = Math.max(25, Math.min(75, (eventMove.clientY - rect.top) / rect.height * 100));
      split.style.setProperty('--vertical-split', `${percent}%`);
    }
  };
  const up = () => { handle.classList.remove('dragging'); handle.removeEventListener('pointermove', move); handle.removeEventListener('pointerup', up); };
  handle.addEventListener('pointermove', move); handle.addEventListener('pointerup', up);
});
handle.addEventListener('keydown', event => {
  if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) return;
  event.preventDefault();
  const vertical = window.innerWidth < 1180, property = vertical ? '--vertical-split' : '--split';
  const current = parseFloat(getComputedStyle(split).getPropertyValue(property)) || (vertical ? 54 : 50);
  const delta = ['ArrowLeft', 'ArrowUp'].includes(event.key) ? -3 : 3;
  split.style.setProperty(property, `${Math.max(25, Math.min(75, current + delta))}%`);
});

(async () => {
  detectGPU();
  await poll();
  setInterval(poll, 300);
})();
