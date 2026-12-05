export function roundedRect(
    context: CanvasRenderingContext2D,
    x: number,
    y: number,
    width: number,
    height: number,
    radius: number,
): void {
    context.beginPath();
    context.moveTo(x + radius, y);
    context.arcTo(x + width, y, x + width, y + height, radius);
    context.arcTo(x + width, y + height, x, y + height, radius);
    context.arcTo(x, y + height, x, y, radius);
    context.arcTo(x, y, x + width, y, radius);
    context.closePath();
}

export function cutCornerCardPath(
    context: CanvasRenderingContext2D,
    x: number,
    y: number,
    width: number,
    height: number,
    topCut = 48,
    bottomCut = 56,
): void {
    context.beginPath();
    context.moveTo(x + topCut, y);
    context.lineTo(x + width - topCut, y);
    context.lineTo(x + width, y + topCut);
    context.lineTo(x + width, y + height - bottomCut);
    context.lineTo(x + width - bottomCut, y + height);
    context.lineTo(x + bottomCut, y + height);
    context.lineTo(x, y + height - bottomCut);
    context.lineTo(x, y + topCut);
    context.closePath();
}

export function truncate(value: string, max = 28): string {
    return value.length > max ? `${value.slice(0, max - 1)}…` : value;
}

export function line(
    context: CanvasRenderingContext2D,
    text: string,
    x: number,
    y: number,
    maxWidth: number,
    maxChars = 28,
): void {
    context.fillText(truncate(text, maxChars), x, y, maxWidth);
}

export function canvasToBlob(canvas: HTMLCanvasElement): Promise<Blob | null> {
    return new Promise<Blob | null>((resolve) =>
        canvas.toBlob(resolve, 'image/png'),
    );
}

export function downloadBlob(blob: Blob, filename: string): void {
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    anchor.click();
    URL.revokeObjectURL(url);
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
    if (!text) return false;

    try {
        await navigator.clipboard.writeText(text);
        return true;
    } catch {
        try {
            const input = document.createElement('textarea');
            input.value = text;
            input.setAttribute('readonly', '');
            input.style.position = 'fixed';
            input.style.opacity = '0';
            document.body.appendChild(input);
            input.select();
            document.execCommand('copy');
            input.remove();
            return true;
        } catch {
            return false;
        }
    }
}

export function playerInitials(name: string): string {
    return name
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map((part) => part[0]?.toLocaleUpperCase('pt-BR') ?? '')
        .slice(0, 2)
        .join('');
}
