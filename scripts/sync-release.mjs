import { mkdirSync, copyFileSync, existsSync } from 'node:fs'
import { dirname, resolve } from 'node:path'

// 把唯一的事实来源（miniapp/config/release.json）同步到管理端静态根目录，
// 使 https://cat2.mindbase.fun/release.json 可直接访问，供小程序运行时读取。
const src = resolve('apps/miniapp/src/config/release.json')
const dest = resolve('apps/admin-web/public/release.json')

if (!existsSync(src)) {
  console.error(`[release] 缺少源文件: ${src}`)
  process.exit(1)
}
mkdirSync(dirname(dest), { recursive: true })
copyFileSync(src, dest)
console.log(`[release] ${src} -> ${dest}`)
