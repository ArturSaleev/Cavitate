import {useEffect, useState} from 'react';
import {fetchAPI} from '../utils/api';

export function AgentGeneratedImage({src, alt, ru}: {src?: string; alt?: string; ru: boolean}) {
    const [url, setURL] = useState('');
    const [failed, setFailed] = useState(false);
    // Only fetch protected generated artifacts. Markdown cannot trigger arbitrary requests.
    const allowed = !!src && /^\/api\/pro\/ai\/projects\/\d+\/agents\/[a-zA-Z0-9_-]+\/images\/[0-9a-f-]{36}$/.test(src);
    useEffect(() => {
        setURL(''); setFailed(false);
        if (!allowed || !src) return;
        const controller = new AbortController();
        let objectURL = '';
        void fetchAPI(src, {signal: controller.signal}).then(async response => {
            if (!response.ok || !response.headers.get('Content-Type')?.startsWith('image/png')) throw new Error('Image unavailable');
            const blob = await response.blob();
            if (controller.signal.aborted) return;
            objectURL = URL.createObjectURL(blob); setURL(objectURL);
        }).catch(() => {if (!controller.signal.aborted) setFailed(true);});
        return () => {controller.abort(); if (objectURL) URL.revokeObjectURL(objectURL);};
    }, [src, allowed]);
    if (!allowed) return alt ? <span>{alt}</span> : null;
    if (failed) return <span role="status">{ru ? 'Изображение недоступно' : 'Image unavailable'}</span>;
    if (!url) return <span role="status">{ru ? 'Загрузка изображения…' : 'Loading image…'}</span>;
    return <span className="my-3 block space-y-2">
        <img src={url} alt={alt || (ru ? 'Созданное изображение' : 'Generated image')} className="h-auto max-h-[36rem] max-w-full rounded-xl object-contain"/>
        <a href={url} download="generated-image.png" className="text-sm underline underline-offset-4">{ru ? 'Скачать PNG' : 'Download PNG'}</a>
    </span>;
}
