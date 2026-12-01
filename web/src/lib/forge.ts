export interface ForgeLink {
    url: string;
    label: string;
    shortLabel: string;
    provider: string;
}

/** Turns a Git remote URL into the repository's HTTPS web URL. */
export function remoteWebURL(remote: string | undefined): string | null {
    const value = (remote ?? '').trim();
    if (!value) return null;

    if (value.startsWith('git@')) {
        const separator = value.indexOf(':');
        if (separator <= 4) return null;
        const host = value.slice(4, separator);
        const path = value.slice(separator + 1);
        if (host === 'ssh.dev.azure.com' || host === 'vs-ssh.visualstudio.com') {
            return azureSSHWebURL(host, path);
        }
        return `https://${host}/${cleanRepoPath(path)}`;
    }

    if (value.startsWith('ssh://')) {
        try {
            const parsed = new URL(value);
            if (
                parsed.hostname === 'ssh.dev.azure.com' ||
                parsed.hostname === 'vs-ssh.visualstudio.com'
            ) {
                return azureSSHWebURL(parsed.hostname, parsed.pathname);
            }
            return `https://${parsed.hostname}/${cleanRepoPath(parsed.pathname)}`;
        } catch {
            return null;
        }
    }

    if (value.startsWith('http://') || value.startsWith('https://')) {
        try {
            const parsed = new URL(value);
            parsed.username = '';
            parsed.password = '';
            parsed.hash = '';
            parsed.search = '';
            return `${parsed.protocol}//${parsed.host}/${cleanRepoPath(parsed.pathname)}`;
        } catch {
            return null;
        }
    }

    // Local paths and file:// remotes have no web page.
    return null;
}

/**
 * Azure DevOps SSH remotes use v3/<organisation>/<project>/<repository>.
 * Convert them to the HTTPS repository page.
 */
function azureSSHWebURL(host: string, path: string): string | null {
    const parts = path.replace(/^\/+/, '').split('/');
    if (parts.length < 4 || parts[0] !== 'v3') return null;
    const decode = (value: string): string => {
        try {
            return decodeURIComponent(value);
        } catch {
            return value;
        }
    };
    const organisation = decode(parts[1]);
    const project = parts.slice(2, -1).map(decode).join('/');
    const repository = decode(parts[parts.length - 1]).replace(/\.git$/, '');
    const encodedProject = project.split('/').map(encodeURIComponent).join('/');
    const encodedRepository = encodeURIComponent(repository);
    if (host === 'vs-ssh.visualstudio.com') {
        return `https://${organisation}.visualstudio.com/${encodedProject}/_git/${encodedRepository}`;
    }
    return `https://dev.azure.com/${encodeURIComponent(organisation)}/${encodedProject}/_git/${encodedRepository}`;
}

/**
 * Reduces a ref from the inventory to the bare branch name a forge expects:
 * full refs lose their prefix and remote-tracking refs lose their remote.
 * Azure DevOps rejects the create-PR page for anything but a bare name.
 */
function branchName(ref: string, remotes: readonly string[]): string {
    const name = ref.replace(/^refs\/heads\//, '').replace(/^refs\/remotes\//, '');
    const ordered = [...remotes].sort((a, b) => b.length - a.length);
    for (const remote of ordered) {
        if (name.startsWith(`${remote}/`)) return name.slice(remote.length + 1);
    }
    return name;
}

function cleanRepoPath(path: string): string {
    return path
        .replace(/^\/+/, '')
        .replace(/\/+$/, '')
        .replace(/\.git$/, '');
}

/** Builds the provider's compare or pull/merge-request page for two branches. */
export function forgeCompareLink(
    remote: string | undefined,
    base: string,
    head: string,
    remotes: readonly string[] = []
): ForgeLink | null {
    const web = remoteWebURL(remote);
    if (!web) return null;
    const host = new URL(web).hostname.toLowerCase();
    const baseBranch = branchName(base, remotes);
    const headBranch = branchName(head, remotes);
    const baseName = encodeURIComponent(baseBranch);
    const headName = encodeURIComponent(headBranch);
    const basePath = baseBranch.split('/').map(encodeURIComponent).join('/');
    const headPath = headBranch.split('/').map(encodeURIComponent).join('/');

    if (host.includes('github')) {
        return {
            url: `${web}/compare/${basePath}...${headPath}?expand=1`,
            label: 'Open pull request',
            shortLabel: 'PR',
            provider: 'GitHub',
        };
    }
    if (host.includes('gitlab')) {
        return {
            url: `${web}/-/merge_requests/new?merge_request%5Bsource_branch%5D=${headName}&merge_request%5Btarget_branch%5D=${baseName}`,
            label: 'Open merge request',
            shortLabel: 'MR',
            provider: 'GitLab',
        };
    }
    if (host.includes('bitbucket')) {
        return {
            url: `${web}/pull-requests/new?source=${headName}&dest=${baseName}`,
            label: 'Open pull request',
            shortLabel: 'PR',
            provider: 'Bitbucket',
        };
    }
    const path = new URL(web).pathname.toLowerCase();
    if (host === 'dev.azure.com' || host.endsWith('.visualstudio.com') || path.includes('/_git/')) {
        return {
            url: `${web}/pullrequestcreate?sourceRef=${encodeURIComponent(headBranch)}&targetRef=${encodeURIComponent(baseBranch)}`,
            label: 'Open pull request',
            shortLabel: 'PR',
            provider: 'Azure DevOps',
        };
    }
    if (host.includes('codeberg') || host.includes('forgejo') || host.includes('gitea')) {
        return {
            url: `${web}/compare/${basePath}...${headPath}`,
            label: 'Open pull request',
            shortLabel: 'PR',
            provider: 'Forgejo',
        };
    }
    return null;
}
