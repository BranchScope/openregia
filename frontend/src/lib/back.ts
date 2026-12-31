/** Who wants to hear about the back button before the router does. The browser tells in the order of who asked first, so this one is loaded before it. */
export const back: { ask?: (e: PopStateEvent) => void } = {}

addEventListener('popstate', (e) => back.ask?.(e))
