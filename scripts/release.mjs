#!/usr/bin/env node
/**
 * 发布流水线（本仓库）：契约生成 → 类型检查 → 构建 → 冒烟。
 *
 * 设计原则：
 * - 失败即停，绝不在检查未通过时继续下一步；
 * - 不碰线上：只做本地生成/构建 + 只读冒烟（readyz / users/me / feed）；
 * - 生成物是否提交由人判断，脚本只提示。
 *
 * 用法：
 *   node scripts/release.mjs                # 全流程（gen → typecheck → build）
 *   node scripts/release.mjs --help
 *   node scripts/release.mjs --skip-gen     # 只做类型检查 + 构建
 *   node scripts/release.mjs --smoke http://127.0.0.1:8080 --token <access_token>
 *   node scripts/release.mjs --dry-run      # 只打印将执行的命令
 *
 * 前置：Node ≥ 18；`corepack pnpm`（或 PATH 中的 pnpm）；gen 需要 Go 1.24+（go tool）。
 * 首次需先安装依赖：`make install`（= corepack pnpm install）。
 */
import { spawnSync } from 'node:child_process'
import { existsSync, mkdirSync, readdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const WIN = process.platform === 'win32'

const args = process.argv.slice(2)
const has = (flag) => args.includes(flag)
const valueOf = (flag) => {
  const i = args.indexOf(flag)
  return i >= 0 ? args[i + 1] : undefined
}

if (has('--help') || has('-h')) {
  console.log(`发布流水线

  node scripts/release.mjs [选项]

  --skip-gen          跳过契约生成
  --skip-typecheck    跳过类型检查
  --skip-build        跳过构建
  --smoke <baseUrl>   构建后对指定后端做只读冒烟（默认 http://127.0.0.1:8080）
  --token <token>     冒烟用的 Access Token（可选；给了才检查 users/me 与 feed）
  --dry-run           只打印命令，不执行
  -h, --help          显示帮助

  环境要求：Node ≥ 18；corepack pnpm（或 pnpm）；gen 需要 Go（go tool oapi-codegen）。
  首次先安装依赖：make install`)
  process.exit(0)
}

const DRY = has('--dry-run')
const SKIP_GEN = has('--skip-gen')
const SKIP_TYPECHECK = has('--skip-typecheck')
const SKIP_BUILD = has('--skip-build')
const SMOKE_BASE = valueOf('--smoke')
const TOKEN = valueOf('--token')

const results = []

function run(cmd, cmdArgs, cwd = ROOT) {
  const line = [cmd, ...cmdArgs].join(' ')
  console.log(`\n\x1b[36m$ ${line}\x1b[0m  \x1b[90m(${path.relative(ROOT, cwd) || '.'})\x1b[0m`)
  if (DRY) return true
  const r = spawnSync(cmd, cmdArgs, { cwd, stdio: 'inherit', shell: WIN })
  if (r.error) {
    console.error(`\x1b[31m执行失败：${r.error.message}\x1b[0m`)
    return false
  }
  return r.status === 0
}

function capture(cmd, cmdArgs, cwd = ROOT) {
  const r = spawnSync(cmd, cmdArgs, { cwd, encoding: 'utf8', shell: WIN })
  return r.status === 0 ? (r.stdout || '').trim() : ''
}

function step(name, fn) {
  console.log(`\n\x1b[1m▶ ${name}\x1b[0m`)
  const ok = fn()
  results.push({ name, ok })
  if (!ok) {
    console.error(`\n\x1b[31m✗ ${name} 失败，后续步骤已停止。\x1b[0m`)
    summary()
    process.exit(1)
  }
  console.log(`\x1b[32m✓ ${name}\x1b[0m`)
}

function summary() {
  console.log('\n\x1b[1m—— 结果 ——\x1b[0m')
  for (const r of results) {
    console.log(`  ${r.ok ? '\x1b[32m✓' : '\x1b[31m✗'} ${r.name}\x1b[0m`)
  }
}

// ---- 0. 预检 ----
function preflight() {
  const major = Number(process.versions.node.split('.')[0])
  if (major < 18) {
    console.error(`Node 版本过低：${process.versions.node}，需要 ≥ 18`)
    return false
  }
  if (!existsSync(path.join(ROOT, 'contracts/openapi/mp.yaml'))) {
    console.error('缺少 contracts/openapi/mp.yaml：请在仓库根目录运行')
    return false
  }
  if (!existsSync(path.join(ROOT, 'node_modules')) && !DRY) {
    console.error('未安装前端依赖：先执行 `make install`（corepack pnpm install）再发布')
    return false
  }
  if (!SKIP_GEN && !DRY && !capture('go', ['version'])) {
    console.error('未找到 Go 工具链：生成契约需要 Go 1.24+（go tool oapi-codegen）')
    return false
  }
  if (!DRY) {
    const dirty = capture('git', ['status', '--porcelain'])
    if (dirty) {
      console.warn('\x1b[33m注意：工作区存在未提交改动，生成后请确认 diff 只含本次接口变更。\x1b[0m')
    }
  }
  return true
}

// ---- 1. 契约生成 ----
function gen() {
  const serverDir = path.join(ROOT, 'apps/server')
  if (!run('go', ['tool', 'oapi-codegen', '-config', 'internal/gen/oapi-codegen.yaml', '../../contracts/openapi/mp.yaml'], serverDir)) return false
  if (!run('go', ['tool', 'oapi-codegen', '-config', 'internal/gen/oapi-codegen.admin.yaml', '../../contracts/openapi/admin.yaml'], serverDir)) return false
  if (!run('corepack', ['pnpm', 'exec', 'openapi-typescript', 'contracts/openapi/mp.yaml', '-o', 'packages/api-client/src/schema.d.ts'])) return false
  if (!run('corepack', ['pnpm', 'exec', 'openapi-typescript', 'contracts/openapi/admin.yaml', '-o', 'packages/api-client/src/admin-schema.d.ts'])) return false
  if (!run('node', ['scripts/gen-enums.mjs'])) return false

  const outDir = path.join(ROOT, 'packages/domain-types/src/events')
  if (!DRY) mkdirSync(outDir, { recursive: true })
  const files = readdirSync(path.join(ROOT, 'contracts/events')).filter((f) => f.endsWith('.json'))
  for (const file of files) {
    const name = file.replace(/\.json$/, '')
    const input = `contracts/events/${file}`
    const output = `packages/domain-types/src/events/${name}.ts`
    if (!run('corepack', ['pnpm', 'exec', 'json2ts', input, '-o', output])) return false
  }
  return true
}

// ---- 2. 类型检查 ----
function typecheck() {
  if (!run('corepack', ['pnpm', '--filter', '@catcube/api-client', 'build'])) return false
  if (!run('corepack', ['pnpm', '--filter', '@catcube/admin-web', 'typecheck'])) return false
  if (!run('corepack', ['pnpm', '--filter', '@catcube/miniapp', 'typecheck'])) return false
  return true
}

// ---- 3. 构建 ----
function build() {
  if (!run('corepack', ['pnpm', '--filter', '@catcube/admin-web', 'build'])) return false
  if (!run('corepack', ['pnpm', '--filter', '@catcube/miniapp', 'build:weapp'])) return false
  return true
}

// ---- 4. 冒烟（只读） ----
async function smoke() {
  if (!SMOKE_BASE) return true
  console.log(`\n\x1b[1m▶ 冒烟 ${SMOKE_BASE}\x1b[0m`)
  if (DRY) {
    console.log(`（dry-run）GET ${SMOKE_BASE}/readyz${TOKEN ? ' + /users/me + /feed' : ''}`)
    return true
  }
  const base = SMOKE_BASE.replace(/\/$/, '')
  const get = async (url, withToken = false) => {
    const res = await fetch(url, { headers: withToken && TOKEN ? { Authorization: `Bearer ${TOKEN}` } : {} })
    const text = await res.text()
    return { status: res.status, text }
  }
  try {
    const ready = await get(`${base}/readyz`)
    if (ready.status !== 200) {
      console.error(`✗ /readyz 返回 ${ready.status}`)
      return false
    }
    console.log('  /readyz 200')

    if (TOKEN) {
      const me = await get(`${base}/api/mp/v1/users/me`, true)
      if (me.status !== 200 || !/"code"\s*:\s*0/.test(me.text)) {
        console.error(`✗ /users/me 异常：${me.status} ${me.text.slice(0, 120)}`)
        return false
      }
      console.log('  /users/me 200')

      const feed = await get(`${base}/api/mp/v1/feed?limit=5`, true)
      const types = [...feed.text.matchAll(/"type"\s*:\s*"([^"]+)"/g)].map((m) => m[1])
      console.log(`  /feed 200，类型：${[...new Set(types)].join(', ') || '（空）'}`)
    }
    return true
  } catch (e) {
    console.error(`✗ 冒烟请求失败：${e.message}`)
    return false
  }
}

// ---- 主流程 ----
console.log(`\x1b[1m猫平方发布流水线\x1b[0m  ${DRY ? '\x1b[33m(dry-run)\x1b[0m' : ''}`)

step('预检', preflight)
if (!SKIP_GEN) step('契约生成', gen)
if (!SKIP_TYPECHECK) step('类型检查', typecheck)
if (!SKIP_BUILD) step('构建', build)

if (!SKIP_GEN && !DRY) {
  const changed = capture('git', ['status', '--porcelain', 'packages/api-client/src', 'packages/domain-types/src', 'apps/server/internal/gen'])
  if (changed) {
    console.log('\n\x1b[33m生成物有变更，发布前记得提交：\x1b[0m')
    console.log(changed.split('\n').map((l) => `  ${l}`).join('\n'))
  }
}

const smokeOk = await smoke()
if (SMOKE_BASE) results.push({ name: `冒烟 ${SMOKE_BASE}`, ok: smokeOk })
summary()
if (!smokeOk) process.exit(1)

if (!SKIP_BUILD && !DRY) {
  console.log(`
\x1b[1m下一步（人工，脚本不代做）：\x1b[0m
  1. 微信开发者工具导入 apps/miniapp/dist → 上传
  2. 小程序后台 → 版本管理 → 提交审核 → 发布
  3. 后台确认 downloadFile 合法域名含 bjmpf.com（图片缩略图）
  4. 后端按 deploy/compose/operations.md 重启 api/worker，并用 --smoke 复跑`)
}
