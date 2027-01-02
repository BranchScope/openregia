/** A name nobody else has: for this page, and for what is made on it. Not randomUUID, which wants https. */
export const newId = () => Array.from(crypto.getRandomValues(new Uint8Array(12)), (b) => b.toString(16).padStart(2, '0')).join('')
/** Which page this is: the server tells it what the others do, and not what it has just done itself. */
export const tab = newId()
