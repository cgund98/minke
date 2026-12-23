import type { Attachment } from '../../state/types'

/** Reads pictures so that they can be shown. Other files keep only their name. */
export async function attach(files: Iterable<File>): Promise<Attachment[]> {
  return Promise.all(
    [...files].map(async (file) => ({
      id: crypto.randomUUID(),
      name: file.name,
      image: file.type.startsWith('image/') ? await dataUrl(file) : undefined
    }))
  )
}

function dataUrl(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as string)
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })
}
