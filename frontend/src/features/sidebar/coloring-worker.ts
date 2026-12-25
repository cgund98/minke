// Nothing else belongs here. The build puts code that grammars share into this file if it can, and
// then they import it. In the packaged app that runs the worker a second time, and the new one,
// which has no grammars, gets the messages. vite.config.ts refuses to build that.
const early: MessageEvent[] = []
self.onmessage = (event) => early.push(event)

import('./coloring-messages').then(
  ({ answer }) => {
    self.onmessage = answer
    early.forEach(answer)
  },
  // Reaches the page only as an error that nobody caught.
  (reason) =>
    setTimeout(() => {
      throw reason
    })
)
