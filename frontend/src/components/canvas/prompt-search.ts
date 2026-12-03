import type { PromptInfo } from '../../../bindings/loom/internal/service'

export function filterPrompts(prompts: PromptInfo[], search: string) {
  const query = search.toLocaleLowerCase()
  if (!query) return prompts
  return prompts.filter((prompt) =>
    [prompt.name, prompt.text, prompt.negative].some((value) =>
      value.toLocaleLowerCase().includes(query)
    )
  )
}
