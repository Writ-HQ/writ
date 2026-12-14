/**
 * Text from Intl with its special spaces made plain. Node and browsers put
 * different invisible spaces in formatted dates (a narrow or thin space
 * before "PM" and around a range's dash, a no-break space elsewhere), so a
 * date range rendered on the server would not match the same range
 * rendered in the browser, and React would redraw the part of the page
 * around it. Plain spaces read the same and match everywhere.
 */
export function plainSpaces(text: string): string {
  return text.replace(/[   ]/g, " ");
}
