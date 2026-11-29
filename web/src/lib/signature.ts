// Git's %G? signature statuses mapped to one icon tone and tooltip.
// G good, U good with unknown validity, X expired signature, Y expired key,
// R revoked key, B bad signature, E cannot verify (missing key or signer
// configuration). An unsigned commit carries no status at all.

export type SignatureTone = 'ok' | 'warn' | 'bad';

export interface SignatureInfo {
    tone: SignatureTone;
    label: string;
    title: string;
}

const labels: Record<string, string> = {
    G: 'Good signature',
    U: 'Good signature (validity unknown)',
    X: 'Good signature (expired)',
    Y: 'Good signature (key expired)',
    R: 'Good signature (key revoked)',
    B: 'BAD signature',
    E: 'Signed, not verified',
};

export function signatureInfo(
    status?: string,
    signer?: string,
    key?: string
): SignatureInfo | null {
    if (!status) return null;
    const label = labels[status] ?? 'Signature present';
    const parts = [label];
    if (signer) parts.push(`by ${signer}`);
    if (key) parts.push(`key ${key}`);
    if (status === 'E') {
        parts.push('configure gpg.ssh.allowedSignersFile or import the public key to verify');
    }
    let tone: SignatureTone = 'warn';
    if (status === 'G' || status === 'U') tone = 'ok';
    if (status === 'B' || status === 'R') tone = 'bad';
    return { tone, label, title: parts.join(' · ') };
}
