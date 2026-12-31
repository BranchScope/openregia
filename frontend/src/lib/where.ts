/** Whether the server lets the code added by an administrator run in this page. */
export const ownCode = () => !!document.querySelector('meta[name="openregia-own-code"]')

/** Whether an address belongs to the control panel. The other ones are for the listeners. Same rule in index.html. */
export const inPanel = (path = location.pathname) => /^\/(station|stations|system|account|login|recover|setup)(\/|$)/.test(path)
