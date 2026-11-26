#!/usr/bin/env node
/**
 * 小程序代码自动上传（体验版）——基于微信官方 miniprogram-ci。
 *
 * 注意：本脚本只「上传」代码；「提交审核 / 发布上线」仍需在微信公众平台后台操作
 * （或接入第三方平台 API），任何脚本都无法绕过审核。
 *
 * 前置（一次性，由小程序管理员完成）：
 *   1. 后台「开发管理 → 开发设置 → 小程序代码上传」生成上传密钥，下载 private.<appid>.key；
 *   2. 同页配置 IP 白名单（CI 固定出口 IP；GitHub 托管 runner 出口不固定，需评估风险）；
 *   3. 安装 SDK：`corepack pnpm add -D -w miniprogram-ci`（会更新 lockfile，需提交）。
 *
 * 用法：
 *   WX_APPID=wx1234567890abcdef \
 *   WX_PRIVATE_KEY_PATH=./private.wx1234567890abcdef.key \
 *   node scripts/upload-weapp.mjs --version 1.2.3 --desc "反馈语音+缩略图"
 *
 * 选项：
 *   --version <x.y.z>   版本号（必填）
 *   --desc <text>       版本备注（会显示在后台版本列表）
 *   --robot <1-30>      机器人编号（多人/多流水线并行上传时区分，默认 1）
 *   --appid <wx...>     覆盖 WX_APPID
 *   --key <path>        覆盖 WX_PRIVATE_KEY_PATH
 *   --project <dir>     小程序项目目录（默认 apps/miniapp；可指向临时构建目录）
 *   --dry-run           只校验参数与产物，不真正上传
 *   -h, --help
 */
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')

const args = process.argv.slice(2)
const has = (f) => args.includes(f)
const valueOf = (f) => {
  const i = args.indexOf(f)
  return i >= 0 ? args[i + 1] : undefined
}

// --project 可指向别处的构建目录（如 E:\projects\cat2\.build\apps\miniapp）
const PROJECT_DIR = path.resolve(ROOT, valueOf('--project') || process.env.WX_PROJECT_DIR || 'apps/miniapp')
const DIST_DIR = path.join(PROJECT_DIR, 'dist')

if (has('--help') || has('-h')) {
  const head = (await import('node:fs')).readFileSync(fileURLToPath(import.meta.url), 'utf8').split('\n')
  console.log(head.slice(1, 32).join('\n').replace(/^\s*\*? ?/gm, ''))
  process.exit(0)
}

const DRY = has('--dry-run')
const keyArg = valueOf('--key') || process.env.WX_PRIVATE_KEY_PATH || ''
const KEY_PATH = keyArg ? path.resolve(ROOT, keyArg) : ''
const VERSION = valueOf('--version') || ''
const DESC = valueOf('--desc') || `upload ${new Date().toISOString().slice(0, 16)}`
const ROBOT = Number(valueOf('--robot') || 1)

// 小程序上传的「项目根」是 dist：Taro 会把 project.config.json / app.json 产物拷到那里
const DIST_CONFIG = path.join(DIST_DIR, 'project.config.json')
function distAppID() {
  try {
    return JSON.parse(readFileSync(DIST_CONFIG, 'utf8')).appid || ''
  } catch {
    return ''
  }
}
const APPID = valueOf('--appid') || process.env.WX_APPID || distAppID() || ''

function fail(msg) {
  console.error(`\x1b[31m✗ ${msg}\x1b[0m`)
  process.exit(1)
}

// ---- 参数与产物校验 ----
if (!/^wx[0-9a-f]{16}$/i.test(APPID) || APPID === 'touristappid') {
  fail('缺少或非法的 AppID：用 WX_APPID / --appid 传入（形如 wx1234567890abcdef），或先构建出 dist/project.config.json')
}
if (!/^\d+\.\d+\.\d+$/.test(VERSION)) fail('版本号必须是 x.y.z：用 --version 传入（如 1.2.3）')
if (!Number.isInteger(ROBOT) || ROBOT < 1 || ROBOT > 30) fail('--robot 需为 1–30 的整数')
if (!KEY_PATH || !existsSync(KEY_PATH)) fail(`上传密钥不存在：${KEY_PATH || '(未指定)'}（后台「开发管理 → 开发设置 → 小程序代码上传」下载 private.${APPID}.key）`)

if (!existsSync(DIST_CONFIG)) fail('缺少 apps/miniapp/dist/project.config.json：先执行 make release（Taro 构建会生成到 dist）')
if (!existsSync(path.join(DIST_DIR, 'app.json'))) fail('缺少 apps/miniapp/dist/app.json：构建产物不完整，重新 make release')

// 产物是否比源码旧（避免上传旧包）
const newest = (dir, exts) => {
  let max = 0
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist') continue
    const p = path.join(dir, entry.name)
    const st = entry.isDirectory() ? null : statSync(p)
    if (st && exts.some((e) => entry.name.endsWith(e))) max = Math.max(max, st.mtimeMs)
    if (entry.isDirectory()) max = Math.max(max, newest(p, exts))
  }
  return max
}
const srcTime = newest(path.join(PROJECT_DIR, 'src'), ['.ts', '.tsx', '.css', '.json'])
const distTime = Math.max(statSync(path.join(DIST_DIR, 'app.js'), { throwIfNoEntry: false })?.mtimeMs ?? 0, newest(DIST_DIR, ['.js']))
if (srcTime > distTime) {
  console.warn('\x1b[33m警告：src 有比 dist 更新的文件，可能上传旧包；建议先 make release\x1b[0m')
}

const ciSetting = { es6: true, minify: true, autoPrefixWXSS: true }
console.log(`AppID     ${APPID}`)
console.log(`版本      ${VERSION}`)
console.log(`备注      ${DESC}`)
console.log(`机器人    ${ROBOT}`)
console.log(`源码      ${PROJECT_DIR}`)
console.log(`上传目录  ${DIST_DIR}`)
console.log(`密钥      ${KEY_PATH}`)

if (DRY) {
  console.log('\n\x1b[33m(dry-run) 参数与产物校验通过，未上传。\x1b[0m')
  process.exit(0)
}

// ---- 上传 ----
let ci
try {
  if (process.env.MINIPROGRAM_CI_PATH) {
    // 未作为仓库依赖安装时，可指向任意已安装目录（如 .tools/wxci/node_modules/miniprogram-ci）
    const { createRequire } = await import('node:module')
    ci = createRequire(import.meta.url)(process.env.MINIPROGRAM_CI_PATH)
  } else {
    const mod = await import('miniprogram-ci')
    ci = mod.default ?? mod
  }
} catch {
  fail('未安装 miniprogram-ci：执行 `corepack pnpm add -D -w miniprogram-ci`，或设置 MINIPROGRAM_CI_PATH 指向已安装的 miniprogram-ci 目录')
}

const project = new ci.Project({
  appid: APPID,
  type: 'miniProgram',
  projectPath: DIST_DIR,
  privateKeyPath: KEY_PATH,
  ignores: ['**/*.map'],
})

try {
  const result = await ci.upload({
    project,
    version: VERSION,
    desc: DESC,
    robot: ROBOT,
    setting: ciSetting,
    onProgressUpdate: (p) => {
      if (typeof p === 'string') process.stdout.write(`\r${p}`)
    },
  })
  console.log('\n\x1b[32m✓ 上传成功（体验版/开发版），还需到微信公众平台提交审核并发布\x1b[0m')
  if (result) console.log(result)
} catch (e) {
  fail(`上传失败：${e?.message || e}`)
}
