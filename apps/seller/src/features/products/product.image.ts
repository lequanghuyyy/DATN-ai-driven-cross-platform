export const PRODUCT_IMAGE_ACCEPT = '.jpg,.jpeg,.jfif,.png,.webp,.avif,image/jpeg,image/png,image/webp,image/avif';
const MAX_BYTES = 5 * 1024 * 1024;
const MAX_INPUT_BYTES = 30 * 1024 * 1024;

export type PreparedProductImage = { file: File; width: number; height: number; adjusted: boolean };

function imageType(bytes: Uint8Array): string | null {
  if (bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff) return 'image/jpeg';
  if ([137, 80, 78, 71, 13, 10, 26, 10].every((byte, index) => bytes[index] === byte)) return 'image/png';
  const text = new TextDecoder('ascii').decode(bytes);
  if (text.startsWith('RIFF') && text.slice(8, 12) === 'WEBP') return 'image/webp';
  if (text.slice(4, 8) === 'ftyp' && /avif|avis/.test(text.slice(8))) return 'image/avif';
  return null;
}

async function loadImage(blob: Blob): Promise<HTMLImageElement> {
  const url = URL.createObjectURL(blob);
  try {
    const image = new Image();
    image.src = url;
    await image.decode();
    return image;
  } catch {
    throw new Error('Không đọc được nội dung ảnh. Hãy mở ảnh và xuất lại thành JPG hoặc PNG rồi thử lại.');
  } finally {
    URL.revokeObjectURL(url);
  }
}

/** Trust the file signature, not the filename or the browser's extension-derived MIME type. */
export async function prepareProductImage(source: File): Promise<PreparedProductImage> {
  if (!source.size) throw new Error('Tệp ảnh đang trống. Hãy chọn một ảnh khác.');
  if (source.size > MAX_INPUT_BYTES) throw new Error('Ảnh gốc vượt quá 30 MB. Hãy giảm dung lượng ảnh trước khi chọn.');
  const type = imageType(new Uint8Array(await source.slice(0, 64).arrayBuffer()));
  if (!type) throw new Error('Tệp này không phải ảnh JPG, PNG, WebP hoặc AVIF hợp lệ. Đổi đuôi tệp không làm đổi định dạng ảnh.');
  const typed = new Blob([source], { type });
  const image = await loadImage(typed);
  const width = image.naturalWidth, height = image.naturalHeight;
  if (!width || !height) throw new Error('Ảnh không có kích thước hợp lệ. Hãy chọn một ảnh khác.');
  const native = type === 'image/jpeg' || type === 'image/png';
  const outputType = type === 'image/jpeg' ? 'image/jpeg' : 'image/png';
  const extension = outputType === 'image/jpeg' ? 'jpg' : 'png';
  const name = `${source.name.replace(/\.[^.]+$/, '') || 'anh-san-pham'}.${extension}`;
  if (native && source.size <= MAX_BYTES && width <= 10000 && height <= 10000 && width * height <= 40_000_000) {
    return { file: new File([typed], name, { type: outputType, lastModified: source.lastModified }), width, height, adjusted: type !== source.type };
  }

  // Keep the entire image and PNG transparency. Large images are resized before upload.
  const scale = Math.min(1, 4096 / Math.max(width, height));
  const canvas = document.createElement('canvas');
  let outputWidth = Math.max(1, Math.round(width * scale)), outputHeight = Math.max(1, Math.round(height * scale));
  for (let attempt = 0; attempt < 8; attempt += 1) {
    canvas.width = outputWidth; canvas.height = outputHeight;
    const context = canvas.getContext('2d');
    if (!context) throw new Error('Trình duyệt không xử lý được ảnh. Hãy xuất ảnh thành JPG hoặc PNG dưới 5 MB.');
    context.drawImage(image, 0, 0, outputWidth, outputHeight);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, outputType, 0.9));
    if (!blob) throw new Error('Không chuyển đổi được ảnh. Hãy chọn một ảnh JPG hoặc PNG khác.');
    if (blob.size <= MAX_BYTES) return { file: new File([blob], name, { type: outputType, lastModified: source.lastModified }), width: outputWidth, height: outputHeight, adjusted: true };
    outputWidth = Math.max(1, Math.round(outputWidth * 0.8)); outputHeight = Math.max(1, Math.round(outputHeight * 0.8));
  }
  throw new Error('Ảnh vẫn vượt quá 5 MB sau khi tối ưu. Hãy chọn một ảnh nhỏ hơn.');
}
