import { describe, it, expect } from 'vitest';
import { minify } from '@tdewolff/minify';

describe('minify', () => {
    it('minifies HTML while keeping document tags', async () => {
        const input = "<html><span style=\"color:#ff0000;\">A  phrase</span>";
        const expected = "<html><span style=color:red>A phrase</span>";

        const output = await minify({
            data: input,
            type: 'text/html',
            htmlKeepDocumentTags: true,
        });

        expect(output).toBe(expected);
    });

    it('trims redundant whitespace in an HTML document', async () => {
        const input = "<!doctype html><html><body>  hi  </body></html>";
        const expected = "<!doctype html><html><body>hi</body></html>";

        const output = await minify({
            data: input,
            type: 'text/html',
            htmlKeepDocumentTags: true,
        });

        expect(output).toBe(expected);
    });

    it('minifies CSS declarations', async () => {
        const input = "body { margin: 0px; color: red; }";
        const expected = "body{margin:0;color:red}";

        const output = await minify({
            data: input,
            type: 'text/css',
        });

        expect(output).toBe(expected);
    });

    it('supports the (type, data, config?) overload', async () => {
        const input = "<html><body>  ok </body></html>";
        const expected = "<html><body>ok</body></html>";

        const output = await minify('text/html', input, { htmlKeepDocumentTags: true });

        expect(output).toBe(expected);
    });

    it('treats a null config as default options', async () => {
        const input = "body { margin: 0px; }";
        const expected = "body{margin:0}";

        const output = await minify('text/css', input, null);

        expect(output).toBe(expected);
    });

    it('minifies JavaScript', async () => {
        const input = "function add(a, b) { return a + b; }";
        const expected = "function add(e,t){return e+t}";

        const output = await minify({
            data: input,
            type: 'application/javascript',
        });

        expect(output).toBe(expected);
    });

    it('preserves embedded NULs and the JavaScript after them', async () => {
        const input = 'console.log("𨮓\0here"); foo()';
        expect(await minify('application/javascript', input)).toBe('console.log("𨮓\0here"),foo()');
    });

    it('keeps code after a NUL in a line comment', async () => {
        const input = 'log(1); // \0\nlog(2);';
        expect(await minify({ type: 'application/javascript', data: input })).toBe('log(1),log(2)');
    });

    it('returns an empty string when all input is removed', async () => {
        expect(await minify('text/css', '/* comment */')).toBe('');
    });

    it('handles concurrent minify calls', async () => {
        const jobs = [
            {
                options: {
                    data: "<html>  <body>ok</body>  </html>",
                    type: 'text/html',
                    htmlKeepDocumentTags: true,
                },
                expected: "<html><body>ok</body></html>",
            },
            {
                options: {
                    data: "body { padding: 0px; }",
                    type: 'text/css',
                },
                expected: "body{padding:0}",
            },
            {
                options: {
                    data: "(() => { return 1 + 2; })();",
                    type: 'application/javascript',
                },
                expected: "(()=>1+2)()",
            },
        ] as const;

        const outputs = await Promise.all(jobs.map((job) => minify(job.options)));

        jobs.forEach((job, index) => {
            expect(outputs[index]).toBe(job.expected);
        });
    });
});
