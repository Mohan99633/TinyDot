export function encodeImage(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const data = reader.result
      if (typeof data !== 'string' || !data.includes(',')) {
        reject(new Error('Could not read the selected image.'))
        return
      }
      resolve(data.slice(data.indexOf(',') + 1))
    }
    reader.onerror = () => reject(new Error('Could not read the selected image.'))
    reader.readAsDataURL(file)
  })
}
