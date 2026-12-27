import React from 'react'
import {createRoot} from 'react-dom/client'
import './style.css'
import App from './App'
import {installInspectionGuard} from './inspection-guard'
import {initTheme} from './theme'
import {initLocale} from './i18n'
import {installDialogManager} from './dialog-manager'
import {ErrorBoundary} from './error-boundary'
import {UndoRedoProvider} from './undo-redo'
import {DialogHost} from './ui-dialogs'
import {installErrorReporting} from './telemetry'
import {installTruncationTitles} from './truncation-title'
import {installWindowScrollGuard} from './window-scroll-guard'

// Before the first render, so the first paint already has the right theme.
initTheme()
// Interface language + <html lang dir> (French by default; Arabic is RTL).
initLocale()
// Escape / focus trap / focus return for every modal dialog.
installDialogManager()
// Interface errors go to the local crash log (sent only if opted in).
installErrorReporting()
// Text cut by an ellipsis shows its full value on hover.
installTruncationTitles()
installWindowScrollGuard()

if (import.meta.env.PROD) {
    installInspectionGuard()
}

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <ErrorBoundary>
            <UndoRedoProvider>
                <App/>
                <DialogHost/>
            </UndoRedoProvider>
        </ErrorBoundary>
    </React.StrictMode>
)
