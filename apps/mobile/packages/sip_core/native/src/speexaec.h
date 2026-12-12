/*
 * Echo cancellation and noise suppression for the desktops' audio drivers,
 * with speexdsp's echo canceller (MDF) and preprocessor, as baresip audio
 * filter "speexaec". See speexaec.c.
 */
#ifndef SIPCORE_SPEEXAEC_H
#define SIPCORE_SPEEXAEC_H

#include <stdbool.h>

int  speexaec_register(void);
void speexaec_unregister(void);
void speexaec_set(bool echo_cancel, bool noise_suppress);

#endif
