import { errorText } from './errors';
import * as TachographService from '../../bindings/github.com/TheFranconianCoder/tachograph/internal/app/wailsservice';

export { errorText };

/** Call the Wails-bound application service with one JSON request. */
export async function apiCall<T>(
    method: string,
    path: string,
    body?: unknown
): Promise<T> {
    const payload = body === undefined ? '' : JSON.stringify(body);
    const text = await TachographService.Invoke(method, path, payload);
    if (!text) return undefined as T;
    return JSON.parse(text) as T;
}
