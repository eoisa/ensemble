// The API's empty post route is the broadest audience. Promoting a
// derived post preserves the narrower route inherited from its inputs.
export const destinations = [
  ['local', 'Local only'],
  ['openai', 'Local and OpenAI'],
  ['anthropic', 'Local and Anthropic'],
  ['models', 'Local, OpenAI and Anthropic'],
  ['', 'All routes, including GitHub'],
] as const

export function destinationName(route?: string) {
  return destinations.find(([id]) => id === (route ?? ''))?.[1] ?? 'Unrecognized route'
}

export function publicationNotice(route?: string) {
  return (route ?? '') === ''
    ? 'Teams authorized to publish on GitHub can use this finding.'
    : 'Teams with GitHub publishing access cannot use this finding.'
}
