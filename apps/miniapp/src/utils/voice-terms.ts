// 语音识别同音词纠正：只做「同音错字 → 正确术语」，不做语义改写。
// 条目保持少量、高置信，避免误替换；新增词对需在真机录音样本上验证过。

const TERM_FIXES: ReadonlyArray<readonly [RegExp, string]> = [
  [/板金|扳金|钣精/g, '钣金'],
  [/折湾/g, '折弯'],
  [/激光切隔/g, '激光切割'],
  [/注朔/g, '注塑'],
  [/剪版/g, '剪板'],
]

/** 对识别文本做术语纠正；未命中时原样返回。 */
export function applyTermFixes(text: string): string {
  let out = text
  for (const [pattern, to] of TERM_FIXES) out = out.replace(pattern, to)
  return out
}
