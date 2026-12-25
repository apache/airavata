package org.apache.airavata.monitor;

/** The notice is about a job that is not in the registry, unlike a failure to reach the registry or the queue. */
public class UnknownJobException extends MonitoringException {

    public UnknownJobException(String message) {
        super(message);
    }
}
